package template

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed data/*.json
var bundled embed.FS

type Page struct {
	Width       float64 `json:"width"`
	Height      float64 `json:"height"`
	Unit        string  `json:"unit"`
	PaperSize   string  `json:"paperSize"`
	Orientation string  `json:"orientation"`
	Origin      string  `json:"origin"`
}

type Area struct {
	ID                string  `json:"id"`
	Section           string  `json:"section"`
	QuestionNumber    int     `json:"questionNumber"`
	SubquestionNumber int     `json:"subquestionNumber"`
	OptionCode        string  `json:"optionCode"`
	OptionLabel       string  `json:"optionLabel"`
	X                 float64 `json:"x"`
	Y                 float64 `json:"y"`
	Width             float64 `json:"width"`
	Height            float64 `json:"height"`
	CoordinateUnit    string  `json:"coordinateUnit"`
}

type IdentityArea struct {
	ID             string  `json:"id"`
	X              float64 `json:"x"`
	Y              float64 `json:"y"`
	Width          float64 `json:"width"`
	Height         float64 `json:"height"`
	CoordinateUnit string  `json:"coordinateUnit"`
	Method         string  `json:"method"`
}

type Definition struct {
	ID                 string         `json:"id"`
	Name               string         `json:"name"`
	Version            string         `json:"version"`
	SourceFile         string         `json:"sourceFile"`
	SourceSHA256       string         `json:"sourceSHA256"`
	Status             string         `json:"status"`
	Page               Page           `json:"page"`
	RegistrationPoints []Point        `json:"registrationPoints"`
	IdentityAreas      []IdentityArea `json:"identityAreas"`
	Areas              []Area         `json:"areas"`
	SectionCounts      map[string]int `json:"sectionCounts"`
	ValidationNotes    []string       `json:"validationNotes"`
}

type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func LoadBundled() (Definition, error) {
	files, err := fs.Glob(bundled, "data/*.json")
	if err != nil {
		return Definition{}, fmt.Errorf("list bundled templates: %w", err)
	}
	if len(files) != 1 {
		return Definition{}, fmt.Errorf("expected one bundled template, found %d", len(files))
	}
	data, err := bundled.ReadFile(files[0])
	if err != nil {
		return Definition{}, fmt.Errorf("read bundled template: %w", err)
	}
	var definition Definition
	if err := json.Unmarshal(data, &definition); err != nil {
		return Definition{}, fmt.Errorf("decode bundled template: %w", err)
	}
	if err := definition.Validate(); err != nil {
		return Definition{}, fmt.Errorf("validate bundled template: %w", err)
	}
	return definition, nil
}

func (d Definition) Validate() error {
	if strings.TrimSpace(d.ID) == "" || strings.TrimSpace(d.Name) == "" || strings.TrimSpace(d.Version) == "" {
		return errors.New("template id, name, and version are required")
	}
	if d.Page.Width <= 0 || d.Page.Height <= 0 || d.Page.Unit != "pt" || d.Page.Origin != "top-left" || (d.Page.Orientation != "portrait" && d.Page.Orientation != "landscape") {
		return errors.New("page must have positive point dimensions and a top-left origin")
	}
	if len(d.Areas) != 190 {
		return fmt.Errorf("template must contain 190 answer areas, got %d", len(d.Areas))
	}
	if len(d.IdentityAreas) != 4 {
		return fmt.Errorf("template must contain 4 writable identity areas, got %d", len(d.IdentityAreas))
	}
	expectedCounts := map[string]int{"A": 125, "B": 25, "C": 40}
	actualCounts := map[string]int{}
	seen := make(map[string]struct{}, len(d.Areas))
	for _, area := range d.Areas {
		if area.ID == "" || area.Width <= 0 || area.Height <= 0 || area.CoordinateUnit != "pt" {
			return fmt.Errorf("area %q has missing id, dimensions, or point unit", area.ID)
		}
		if area.X < 0 || area.Y < 0 || area.X+area.Width > d.Page.Width+0.1 || area.Y+area.Height > d.Page.Height+0.1 {
			return fmt.Errorf("area %q lies outside the page", area.ID)
		}
		key := fmt.Sprintf("%s/%d/%d/%s", area.Section, area.QuestionNumber, area.SubquestionNumber, area.OptionCode)
		if _, exists := seen[key]; exists {
			return fmt.Errorf("duplicate answer area %s", key)
		}
		seen[key] = struct{}{}
		if !validArea(area) {
			return fmt.Errorf("invalid section/question/option mapping in area %q", area.ID)
		}
		actualCounts[area.Section]++
	}
	for section, expected := range expectedCounts {
		if actualCounts[section] != expected {
			return fmt.Errorf("section %s must contain %d areas, got %d", section, expected, actualCounts[section])
		}
		if d.SectionCounts[section] != expected {
			return fmt.Errorf("section count metadata for %s must be %d", section, expected)
		}
	}
	if d.SectionCounts["total"] != len(d.Areas) {
		return errors.New("total section count does not match area count")
	}
	identityIDs := make(map[string]struct{}, len(d.IdentityAreas))
	for _, area := range d.IdentityAreas {
		if area.ID == "" || area.Width <= 0 || area.Height <= 0 || area.CoordinateUnit != "pt" || area.Method != "printed dotted guide" {
			return fmt.Errorf("invalid identity area %q", area.ID)
		}
		if area.X < 0 || area.Y < 0 || area.X+area.Width > d.Page.Width+0.1 || area.Y+area.Height > d.Page.Height+0.1 {
			return fmt.Errorf("identity area %q lies outside the page", area.ID)
		}
		if _, exists := identityIDs[area.ID]; exists {
			return fmt.Errorf("duplicate identity area %q", area.ID)
		}
		identityIDs[area.ID] = struct{}{}
	}
	return nil
}

func validArea(area Area) bool {
	switch area.Section {
	case "A":
		return area.SubquestionNumber == 0 && contains([]int{1, 2, 3, 4, 6, 7, 10, 11, 12, 13, 15, 17, 18, 19, 21, 22, 23, 24, 26, 27, 28, 30, 31, 32, 34}, area.QuestionNumber) && containsString([]string{"A", "B", "C", "D", "E"}, area.OptionCode) && area.OptionLabel == area.OptionCode
	case "B":
		return area.SubquestionNumber == 0 && contains([]int{5, 9, 16, 25, 33}, area.QuestionNumber) && containsString([]string{"1", "2", "3", "4", "5"}, area.OptionCode) && area.OptionLabel == "Pilihan "+area.OptionCode
	case "C":
		labels := map[int][]string{8: {"Benar", "Salah"}, 14: {"Sesuai", "Tidak Sesuai"}, 20: {"Benar", "Salah"}, 29: {"Benar", "Salah"}, 35: {"Sesuai", "Tidak Sesuai"}}
		if area.SubquestionNumber < 1 || area.SubquestionNumber > 4 || !contains([]int{8, 14, 20, 29, 35}, area.QuestionNumber) || !containsString([]string{"1", "2"}, area.OptionCode) {
			return false
		}
		return area.OptionLabel == labels[area.QuestionNumber][int(area.OptionCode[0]-'1')]
	default:
		return false
	}
}

func contains(values []int, value int) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func containsString(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
