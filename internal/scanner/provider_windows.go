//go:build windows

package scanner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

const (
	wiaDeviceScanner        = 1
	wiaIntentGray           = 0x10002
	wiaPropertyIntent       = 6146
	wiaPropertyXRes         = 6147
	wiaPropertyYRes         = 6148
	wiaPropertyXPos         = 6149
	wiaPropertyYPos         = 6150
	wiaPropertyXExtent      = 6151
	wiaPropertyYExtent      = 6152
	wiaPropertyOrientation  = 6156
	wiaOrientationPortrait  = 0
	wiaOrientationLandscape = 1
	pngFormatID             = "{B96B3CAF-0728-11D3-9D7B-0000F81EF32E}"
)

type wiaProvider struct{}

func newPlatformProvider() Provider { return wiaProvider{} }

func withCOM[T any](work func() (T, error)) (value T, err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err = ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		return value, fmt.Errorf("initialize Windows imaging: %w", err)
	}
	defer ole.CoUninitialize()
	return work()
}

func wiaManager() (*ole.IDispatch, error) {
	unknown, err := oleutil.CreateObject("WIA.DeviceManager")
	if err != nil {
		return nil, fmt.Errorf("start Windows Image Acquisition: %w", err)
	}
	defer unknown.Release()
	manager, err := unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return nil, fmt.Errorf("open WIA device manager: %w", err)
	}
	return manager, nil
}

func dispatchProperty(disp *ole.IDispatch, name string) (*ole.IDispatch, error) {
	value, err := oleutil.GetProperty(disp, name)
	if err != nil {
		return nil, err
	}
	defer value.Clear()
	result := value.ToIDispatch()
	if result == nil {
		return nil, fmt.Errorf("WIA property %q is not an object", name)
	}
	value.VT = ole.VT_EMPTY
	return result, nil
}

func stringProperty(disp *ole.IDispatch, name string) (string, error) {
	value, err := oleutil.GetProperty(disp, name)
	if err != nil {
		return "", err
	}
	defer value.Clear()
	return value.ToString(), nil
}

func intProperty(disp *ole.IDispatch, name string) (int64, error) {
	value, err := oleutil.GetProperty(disp, name)
	if err != nil {
		return 0, err
	}
	defer value.Clear()
	switch number := value.Value().(type) {
	case int8:
		return int64(number), nil
	case int16:
		return int64(number), nil
	case int32:
		return int64(number), nil
	case int64:
		return number, nil
	case uint8:
		return int64(number), nil
	case uint16:
		return int64(number), nil
	case uint32:
		return int64(number), nil
	case uint64:
		return int64(number), nil
	case int:
		return int64(number), nil
	default:
		return 0, fmt.Errorf("WIA property %q is not numeric", name)
	}
}

func (wiaProvider) List() ([]Device, error) {
	return withCOM(func() ([]Device, error) {
		manager, err := wiaManager()
		if err != nil {
			return nil, err
		}
		defer manager.Release()
		infos, err := dispatchProperty(manager, "DeviceInfos")
		if err != nil {
			return nil, fmt.Errorf("read WIA device list: %w", err)
		}
		defer infos.Release()
		countValue, err := oleutil.GetProperty(infos, "Count")
		if err != nil {
			return nil, fmt.Errorf("count WIA devices: %w", err)
		}
		count := int(countValue.Val)
		countValue.Clear()
		devices := make([]Device, 0, count)
		for index := 1; index <= count; index++ {
			infoValue, err := oleutil.GetProperty(infos, "Item", index)
			if err != nil {
				return nil, fmt.Errorf("read WIA device %d: %w", index, err)
			}
			info := infoValue.ToIDispatch()
			if info == nil {
				infoValue.Clear()
				continue
			}
			kind, kindErr := intProperty(info, "Type")
			id, idErr := stringProperty(info, "DeviceID")
			name, nameErr := deviceName(info)
			infoValue.Clear()
			if kindErr != nil || idErr != nil || nameErr != nil {
				return nil, fmt.Errorf("read WIA device properties: %w", errors.Join(kindErr, idErr, nameErr))
			}
			if kind == wiaDeviceScanner {
				devices = append(devices, Device{ID: id, Name: name})
			}
		}
		return devices, nil
	})
}

func deviceName(info *ole.IDispatch) (string, error) {
	properties, err := dispatchProperty(info, "Properties")
	if err != nil {
		return "", err
	}
	defer properties.Release()
	name, err := oleutil.GetProperty(properties, "Item", "Name")
	if err != nil {
		return "", err
	}
	defer name.Clear()
	property := name.ToIDispatch()
	if property == nil {
		return "", errors.New("WIA device name is unavailable")
	}
	return stringProperty(property, "Value")
}

func (wiaProvider) Scan(request Request, destination string) (Result, error) {
	if strings.TrimSpace(request.DeviceID) == "" {
		return Result{}, errors.New("pilih scanner terlebih dahulu")
	}
	if request.Resolution != 300 && request.Resolution != 600 {
		return Result{}, errors.New("resolusi scanner harus 300 atau 600 DPI")
	}
	orientation := wiaOrientationPortrait
	if request.Orientation == "landscape" {
		orientation = wiaOrientationLandscape
	} else if request.Orientation != "portrait" {
		return Result{}, errors.New("orientasi halaman tidak dikenal")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return Result{}, fmt.Errorf("buat folder sesi scan: %w", err)
	}
	result, err := withCOM(func() (Result, error) {
		manager, err := wiaManager()
		if err != nil {
			return Result{}, err
		}
		defer manager.Release()
		infos, err := dispatchProperty(manager, "DeviceInfos")
		if err != nil {
			return Result{}, fmt.Errorf("baca perangkat WIA: %w", err)
		}
		defer infos.Release()
		countValue, err := oleutil.GetProperty(infos, "Count")
		if err != nil {
			return Result{}, err
		}
		count := int(countValue.Val)
		countValue.Clear()
		var deviceInfo *ole.IDispatch
		var deviceInfoValue *ole.VARIANT
		for index := 1; index <= count; index++ {
			candidateValue, err := oleutil.GetProperty(infos, "Item", index)
			if err != nil {
				return Result{}, err
			}
			candidate := candidateValue.ToIDispatch()
			if candidate == nil {
				candidateValue.Clear()
				continue
			}
			id, idErr := stringProperty(candidate, "DeviceID")
			if idErr == nil && id == request.DeviceID {
				deviceInfo = candidate
				deviceInfoValue = candidateValue
				break
			}
			candidateValue.Clear()
		}
		if deviceInfo == nil {
			return Result{}, errors.New("scanner tidak ditemukan atau sedang offline")
		}
		defer deviceInfoValue.Clear()
		deviceValue, err := oleutil.CallMethod(deviceInfo, "Connect")
		if err != nil {
			return Result{}, fmt.Errorf("hubungkan ke scanner: %w", err)
		}
		defer deviceValue.Clear()
		device := deviceValue.ToIDispatch()
		if device == nil {
			return Result{}, errors.New("driver tidak membuka perangkat scanner")
		}
		items, err := dispatchProperty(device, "Items")
		if err != nil {
			return Result{}, fmt.Errorf("baca sumber scan: %w", err)
		}
		defer items.Release()
		itemValue, err := oleutil.GetProperty(items, "Item", 1)
		if err != nil {
			return Result{}, fmt.Errorf("scanner tidak menyediakan area scan: %w", err)
		}
		defer itemValue.Clear()
		item := itemValue.ToIDispatch()
		if item == nil {
			return Result{}, errors.New("sumber scan tidak valid")
		}
		width, height, err := pagePixelExtents(request.PageWidthPt, request.PageHeightPt, request.Resolution, request.Orientation)
		if err != nil {
			return Result{}, err
		}
		settings := []struct {
			id    int
			value int
		}{{wiaPropertyIntent, wiaIntentGray}, {wiaPropertyOrientation, orientation},
			{wiaPropertyXRes, request.Resolution}, {wiaPropertyYRes, request.Resolution},
			{wiaPropertyXPos, 0}, {wiaPropertyYPos, 0}, {wiaPropertyXExtent, width}, {wiaPropertyYExtent, height}}
		for _, setting := range settings {
			if err := setItemProperty(item, setting.id, setting.value); err != nil {
				return Result{}, fmt.Errorf("driver tidak menerima pengaturan scan (property %d): %w", setting.id, err)
			}
		}
		common, err := oleutil.CreateObject("WIA.CommonDialog")
		if err != nil {
			return Result{}, fmt.Errorf("buka dialog scan WIA: %w", err)
		}
		defer common.Release()
		commonDialog, err := common.QueryInterface(ole.IID_IDispatch)
		if err != nil {
			return Result{}, err
		}
		defer commonDialog.Release()
		imageValue, err := oleutil.CallMethod(commonDialog, "ShowTransfer", item, pngFormatID, true)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "80210064") || strings.Contains(strings.ToLower(err.Error()), "cancel") {
				return Result{}, ErrCancelled
			}
			return Result{}, fmt.Errorf("scan gagal; periksa scanner, kertas, dan driver: %w", err)
		}
		defer imageValue.Clear()
		image := imageValue.ToIDispatch()
		if image == nil {
			return Result{}, errors.New("scanner tidak mengembalikan gambar")
		}
		if _, err := oleutil.CallMethod(image, "SaveFile", destination); err != nil {
			return Result{}, fmt.Errorf("simpan hasil scan: %w", err)
		}
		return Result{Path: destination}, nil
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

func pagePixelExtents(widthPt, heightPt float64, resolution int, orientation string) (int, int, error) {
	if widthPt <= 0 || heightPt <= 0 {
		return 0, 0, errors.New("ukuran halaman template tidak valid")
	}
	width := int(widthPt*float64(resolution)/72 + 0.5)
	height := int(heightPt*float64(resolution)/72 + 0.5)
	if orientation == "landscape" {
		return height, width, nil
	}
	if orientation != "portrait" {
		return 0, 0, errors.New("orientasi halaman tidak dikenal")
	}
	return width, height, nil
}

func setItemProperty(item *ole.IDispatch, propertyID, value int) error {
	properties, err := dispatchProperty(item, "Properties")
	if err != nil {
		return err
	}
	defer properties.Release()
	countValue, err := oleutil.GetProperty(properties, "Count")
	if err != nil {
		return err
	}
	count := int(countValue.Val)
	countValue.Clear()
	for index := 1; index <= count; index++ {
		propertyValue, err := oleutil.GetProperty(properties, "Item", index)
		if err != nil {
			return fmt.Errorf("baca properti scanner %d: %w", index, err)
		}
		property := propertyValue.ToIDispatch()
		if property == nil {
			propertyValue.Clear()
			continue
		}
		currentID, err := intProperty(property, "PropertyID")
		if err != nil {
			propertyValue.Clear()
			return fmt.Errorf("baca ID properti scanner %d: %w", index, err)
		}
		if currentID != int64(propertyID) {
			propertyValue.Clear()
			continue
		}
		updated, err := oleutil.PutProperty(property, "Value", value)
		if updated != nil {
			updated.Clear()
		}
		propertyValue.Clear()
		return err
	}
	return fmt.Errorf("properti %d tidak tersedia pada driver", propertyID)
}
