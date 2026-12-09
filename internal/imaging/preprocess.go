package imaging

import (
	"bytes"
	"errors"
	"fmt"
	_ "golang.org/x/image/bmp"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"math"
)

type Processed struct {
	GrayscalePNG    []byte
	BinaryPNG       []byte
	Threshold       uint8
	Format          string
	Width           int
	Height          int
	SkewDegrees     float64
	RotationApplied bool
	QualityNotes    []string
}

type Region struct {
	X, Y, Width, Height float64
}

func ProcessImage(source []byte) (Processed, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(source))
	if err != nil {
		return Processed{}, fmt.Errorf("baca gambar: %w", err)
	}
	if format != "png" && format != "jpeg" && format != "bmp" {
		return Processed{}, fmt.Errorf("format gambar %q belum didukung", format)
	}
	if config.Width < 16 || config.Height < 16 || int64(config.Width)*int64(config.Height) > 50_000_000 {
		return Processed{}, errors.New("dimensi gambar harus minimal 16 × 16 dan maksimal 50 megapiksel")
	}
	decoded, _, err := image.Decode(bytes.NewReader(source))
	if err != nil {
		return Processed{}, fmt.Errorf("decode gambar: %w", err)
	}
	bounds := decoded.Bounds()
	if bounds.Empty() || bounds.Dx() < 16 || bounds.Dy() < 16 {
		return Processed{}, errors.New("dimensi gambar terlalu kecil untuk preprocessing")
	}
	gray := image.NewGray(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	for y := 0; y < bounds.Dy(); y++ {
		for x := 0; x < bounds.Dx(); x++ {
			gray.SetGray(x, y, color.GrayModel.Convert(decoded.At(bounds.Min.X+x, bounds.Min.Y+y)).(color.Gray))
		}
	}
	denoised := median3x3(gray)
	threshold := otsuThreshold(denoised)
	skew, reliable := estimateSkew(denoised, threshold)
	rotationApplied := reliable && math.Abs(skew) >= 0.15 && math.Abs(skew) <= 2.0
	qualityNotes := make([]string, 0, 4)
	if rotationApplied {
		denoised = rotateGray(denoised, skew)
		threshold = otsuThreshold(denoised)
	} else if reliable && math.Abs(skew) > 2.0 {
		qualityNotes = append(qualityNotes, "Kemiringan halaman lebih dari 2 derajat; periksa dan luruskan scan secara manual.")
	}
	qualityNotes = append(qualityNotes, imageQualityNotes(denoised, threshold)...)
	binary := image.NewGray(denoised.Bounds())
	for y := 0; y < bounds.Dy(); y++ {
		for x := 0; x < bounds.Dx(); x++ {
			value := denoised.GrayAt(x, y).Y
			if value > threshold {
				binary.SetGray(x, y, color.Gray{Y: 255})
			} else {
				binary.SetGray(x, y, color.Gray{Y: 0})
			}
		}
	}
	grayBytes, err := encodePNG(denoised)
	if err != nil {
		return Processed{}, err
	}
	binaryBytes, err := encodePNG(binary)
	if err != nil {
		return Processed{}, err
	}
	return Processed{GrayscalePNG: grayBytes, BinaryPNG: binaryBytes, Threshold: threshold, Format: format,
		Width: config.Width, Height: config.Height, SkewDegrees: skew,
		RotationApplied: rotationApplied, QualityNotes: qualityNotes}, nil
}

func TemplateOverlay(grayscalePNG []byte, pageWidthPt, pageHeightPt float64, regions []Region) ([]byte, error) {
	if pageWidthPt <= 0 || pageHeightPt <= 0 {
		return nil, errors.New("dimensi halaman template tidak valid untuk overlay")
	}
	decoded, err := png.Decode(bytes.NewReader(grayscalePNG))
	if err != nil {
		return nil, fmt.Errorf("baca grayscale untuk overlay: %w", err)
	}
	canvas := image.NewRGBA(decoded.Bounds())
	draw.Draw(canvas, canvas.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	bounds := canvas.Bounds()
	scaleX := float64(bounds.Dx()) / pageWidthPt
	scaleY := float64(bounds.Dy()) / pageHeightPt
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	black := color.RGBA{A: 255}
	stroke := color.RGBA{R: 245, G: 90, B: 42, A: 255}
	for _, region := range regions {
		x0 := bounds.Min.X + int(math.Round(region.X*scaleX))
		y0 := bounds.Min.Y + int(math.Round(region.Y*scaleY))
		x1 := bounds.Min.X + int(math.Round((region.X+region.Width)*scaleX))
		y1 := bounds.Min.Y + int(math.Round((region.Y+region.Height)*scaleY))
		x0, y0 = clamp(x0, bounds.Min.X, bounds.Max.X-1), clamp(y0, bounds.Min.Y, bounds.Max.Y-1)
		x1, y1 = clamp(x1, x0+1, bounds.Max.X), clamp(y1, y0+1, bounds.Max.Y)
		drawOutline(canvas, image.Rect(x0, y0, x1, y1), white, 4)
		drawOutline(canvas, image.Rect(x0+1, y0+1, x1-1, y1-1), black, 2)
		drawOutline(canvas, image.Rect(x0+3, y0+3, x1-3, y1-3), stroke, 1)
	}
	return encodePNG(canvas)
}

func drawOutline(canvas *image.RGBA, rect image.Rectangle, stroke color.RGBA, thickness int) {
	if rect.Dx() <= thickness*2 || rect.Dy() <= thickness*2 {
		return
	}
	paint := image.NewUniform(stroke)
	draw.Draw(canvas, image.Rect(rect.Min.X, rect.Min.Y, rect.Max.X, rect.Min.Y+thickness), paint, image.Point{}, draw.Src)
	draw.Draw(canvas, image.Rect(rect.Min.X, rect.Max.Y-thickness, rect.Max.X, rect.Max.Y), paint, image.Point{}, draw.Src)
	draw.Draw(canvas, image.Rect(rect.Min.X, rect.Min.Y, rect.Min.X+thickness, rect.Max.Y), paint, image.Point{}, draw.Src)
	draw.Draw(canvas, image.Rect(rect.Max.X-thickness, rect.Min.Y, rect.Max.X, rect.Max.Y), paint, image.Point{}, draw.Src)
}

func estimateSkew(img *image.Gray, threshold uint8) (float64, bool) {
	bounds := img.Bounds()
	step := max(1, max(bounds.Dx(), bounds.Dy())/700)
	type point struct{ x, y int }
	points := make([]point, 0, bounds.Dx()*bounds.Dy()/step/step/5)
	for y := bounds.Min.Y + step/2; y < bounds.Max.Y; y += step {
		for x := bounds.Min.X + step/2; x < bounds.Max.X; x += step {
			if img.GrayAt(x, y).Y < threshold {
				points = append(points, point{x: x / step, y: y / step})
			}
		}
	}
	if len(points) < 100 {
		return 0, false
	}
	width, height := bounds.Dx()/step+2, bounds.Dy()/step+2
	scoreAt := func(degrees float64) float64 {
		slope := math.Tan(degrees * math.Pi / 180)
		pad := int(math.Ceil(math.Abs(slope)*float64(width))) + 2
		histogram := make([]uint32, height+2*pad)
		for _, p := range points {
			row := int(math.Round(float64(p.y)-slope*float64(p.x))) + pad
			if row >= 0 && row < len(histogram) {
				histogram[row]++
			}
		}
		var score uint64
		for _, count := range histogram {
			score += uint64(count) * uint64(count)
		}
		return float64(score)
	}
	baseline := scoreAt(0)
	bestScore, bestAngle := baseline, 0.0
	for candidate := -3.0; candidate <= 3.0001; candidate += 0.25 {
		score := scoreAt(candidate)
		if score > bestScore {
			bestScore, bestAngle = score, candidate
		}
	}
	if bestAngle == 0 || bestScore < baseline*1.015 {
		return 0, false
	}
	return bestAngle, true
}

func rotateGray(src *image.Gray, degrees float64) *image.Gray {
	bounds := src.Bounds()
	dst := image.NewGray(bounds)
	angle := degrees * math.Pi / 180
	cosine, sine := math.Cos(angle), math.Sin(angle)
	cx, cy := float64(bounds.Dx()-1)/2, float64(bounds.Dy()-1)/2
	for y := 0; y < bounds.Dy(); y++ {
		dy := float64(y) - cy
		for x := 0; x < bounds.Dx(); x++ {
			dx := float64(x) - cx
			sx := cx + cosine*dx - sine*dy
			sy := cy + sine*dx + cosine*dy
			if sx < 0 || sy < 0 || sx >= float64(bounds.Dx()-1) || sy >= float64(bounds.Dy()-1) {
				dst.SetGray(x, y, color.Gray{Y: 255})
				continue
			}
			x0, y0 := int(sx), int(sy)
			dxPart, dyPart := sx-float64(x0), sy-float64(y0)
			p00 := float64(src.GrayAt(bounds.Min.X+x0, bounds.Min.Y+y0).Y)
			p10 := float64(src.GrayAt(bounds.Min.X+x0+1, bounds.Min.Y+y0).Y)
			p01 := float64(src.GrayAt(bounds.Min.X+x0, bounds.Min.Y+y0+1).Y)
			p11 := float64(src.GrayAt(bounds.Min.X+x0+1, bounds.Min.Y+y0+1).Y)
			top := p00*(1-dxPart) + p10*dxPart
			bottom := p01*(1-dxPart) + p11*dxPart
			value := uint8(math.Round(top*(1-dyPart) + bottom*dyPart))
			dst.SetGray(x, y, color.Gray{Y: value})
		}
	}
	return dst
}

func imageQualityNotes(img *image.Gray, threshold uint8) []string {
	bounds := img.Bounds()
	var histogram [256]uint64
	var total, sum, dark uint64
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			value := img.GrayAt(x, y).Y
			histogram[value]++
			total++
			sum += uint64(value)
			if value < threshold {
				dark++
			}
		}
	}
	mean := float64(sum) / float64(total)
	darkRatio := float64(dark) / float64(total)
	percentile := func(target float64) int {
		wanted := uint64(math.Ceil(target * float64(total)))
		var count uint64
		for value, frequency := range histogram {
			count += frequency
			if count >= wanted {
				return value
			}
		}
		return 255
	}
	var notes []string
	if bounds.Dx() < 1800 || bounds.Dy() < 2800 {
		notes = append(notes, "Resolusi gambar rendah untuk pemeriksaan area jawaban; gunakan scan beresolusi lebih tinggi bila tersedia.")
	}
	if mean < 90 || darkRatio > 0.4 {
		notes = append(notes, "Gambar terlalu gelap atau banyak area terbaca sebagai tinta; periksa pencahayaan dan latar scan.")
	}
	if percentile(0.95)-percentile(0.05) < 70 {
		notes = append(notes, "Kontras gambar rendah; periksa hasil sebelum melanjutkan.")
	}
	if darkRatio < 0.001 {
		notes = append(notes, "Hampir tidak ada konten gelap yang terdeteksi; pastikan file tidak kosong atau terlalu terang.")
	}
	return notes
}

func encodePNG(img image.Image) ([]byte, error) {
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("encode PNG: %w", err)
	}
	return out.Bytes(), nil
}

func median3x3(src *image.Gray) *image.Gray {
	bounds := src.Bounds()
	dst := image.NewGray(bounds)
	var values [9]uint8
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			i := 0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					sx := clamp(x+dx, bounds.Min.X, bounds.Max.X-1)
					sy := clamp(y+dy, bounds.Min.Y, bounds.Max.Y-1)
					values[i] = src.GrayAt(sx, sy).Y
					i++
				}
			}
			for a := 1; a < len(values); a++ {
				v := values[a]
				b := a
				for b > 0 && values[b-1] > v {
					values[b] = values[b-1]
					b--
				}
				values[b] = v
			}
			dst.SetGray(x, y, color.Gray{Y: values[4]})
		}
	}
	return dst
}

func otsuThreshold(img *image.Gray) uint8 {
	var histogram [256]uint64
	bounds := img.Bounds()
	var totalSum uint64
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			value := img.GrayAt(x, y).Y
			histogram[value]++
			totalSum += uint64(value)
		}
	}
	total := uint64(bounds.Dx() * bounds.Dy())
	var backgroundCount, backgroundSum uint64
	bestVariance := -1.0
	bestThreshold := uint8(127)
	for threshold, count := range histogram {
		backgroundCount += count
		if backgroundCount == 0 {
			continue
		}
		foregroundCount := total - backgroundCount
		if foregroundCount == 0 {
			break
		}
		backgroundSum += uint64(threshold) * count
		backgroundMean := float64(backgroundSum) / float64(backgroundCount)
		foregroundMean := float64(totalSum-backgroundSum) / float64(foregroundCount)
		difference := backgroundMean - foregroundMean
		variance := float64(backgroundCount) * float64(foregroundCount) * difference * difference
		if variance > bestVariance {
			bestVariance = variance
			bestThreshold = uint8(threshold)
		}
	}
	return bestThreshold
}

func clamp(value, minValue, maxValue int) int {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}
