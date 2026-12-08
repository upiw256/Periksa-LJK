package scanner

import "errors"

var ErrCancelled = errors.New("scan cancelled")
var ErrUnavailable = errors.New("scanner integration is available only on Windows")

type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Request struct {
	DeviceID     string  `json:"deviceId"`
	Resolution   int     `json:"resolution"`
	Orientation  string  `json:"orientation"`
	PageWidthPt  float64 `json:"pageWidthPt"`
	PageHeightPt float64 `json:"pageHeightPt"`
}

type Result struct {
	Path string `json:"path"`
}

type Provider interface {
	List() ([]Device, error)
	Scan(Request, string) (Result, error)
}

func NewProvider() Provider { return newPlatformProvider() }
