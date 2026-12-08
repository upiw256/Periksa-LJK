package students

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/xuri/excelize/v2"
)

const (
	maxImportBytes = 20 << 20
	maxImportRows  = 10_000
)

func ReadImportFile(path string) ([]Input, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("read import file metadata: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("student import must be a regular file")
	}
	if info.Size() > maxImportBytes {
		return nil, fmt.Errorf("student import exceeds the %d MB file limit", maxImportBytes>>20)
	}

	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv":
		return readCSV(path)
	case ".xlsx":
		return readXLSX(path)
	default:
		return nil, errors.New("student import supports .csv and .xlsx files")
	}
}

func readCSV(path string) ([]Input, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open CSV: %w", err)
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read CSV header: %w", err)
	}
	columns, err := mapHeaders(header)
	if err != nil {
		return nil, err
	}
	var result []Input
	for line := 2; ; line++ {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read CSV row %d: %w", line, err)
		}
		if line > maxImportRows+1 {
			return nil, fmt.Errorf("student import exceeds the %d row limit", maxImportRows)
		}
		if blankRow(row) {
			continue
		}
		result = append(result, inputFromRow(row, columns))
	}
	return result, nil
}

func readXLSX(path string) ([]Input, error) {
	book, err := excelize.OpenFile(path, excelize.Options{
		RawCellValue:      true,
		UnzipSizeLimit:    64 << 20,
		UnzipXMLSizeLimit: 32 << 20,
	})
	if err != nil {
		return nil, fmt.Errorf("open XLSX: %w", err)
	}
	defer book.Close()
	sheets := book.GetSheetList()
	if len(sheets) == 0 {
		return nil, errors.New("XLSX has no worksheets")
	}
	rows, err := book.Rows(sheets[0])
	if err != nil {
		return nil, fmt.Errorf("read first worksheet: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, errors.New("XLSX worksheet is empty")
	}
	header, err := rows.Columns(excelize.Options{RawCellValue: true})
	if err != nil {
		return nil, fmt.Errorf("read XLSX header: %w", err)
	}
	columns, err := mapHeaders(header)
	if err != nil {
		return nil, err
	}
	var result []Input
	line := 1
	for rows.Next() {
		line++
		if line > maxImportRows+1 {
			return nil, fmt.Errorf("student import exceeds the %d row limit", maxImportRows)
		}
		row, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, fmt.Errorf("read XLSX row %d: %w", line, err)
		}
		if !blankRow(row) {
			result = append(result, inputFromRow(row, columns))
		}
	}
	if err := rows.Error(); err != nil {
		return nil, fmt.Errorf("iterate XLSX rows: %w", err)
	}
	return result, nil
}

type headerMap struct {
	fullName, nisn, participantNumber, className int
}

func mapHeaders(header []string) (headerMap, error) {
	columns := headerMap{fullName: -1, nisn: -1, participantNumber: -1, className: -1}
	for index, cell := range header {
		switch normalizeHeader(cell) {
		case "full_name", "nama", "nama_peserta":
			columns.fullName = index
		case "nisn":
			columns.nisn = index
		case "participant_number", "nomor_peserta", "no_peserta":
			columns.participantNumber = index
		case "class_name", "kelas":
			columns.className = index
		}
	}
	if columns.fullName < 0 {
		return headerMap{}, errors.New("student import requires a 'nama' or 'full_name' column")
	}
	return columns, nil
}

func normalizeHeader(value string) string {
	value = strings.TrimPrefix(strings.TrimSpace(strings.ToLower(value)), "\ufeff")
	var builder strings.Builder
	underscore := false
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(r)
			underscore = false
		} else if !underscore && builder.Len() > 0 {
			builder.WriteByte('_')
			underscore = true
		}
	}
	return strings.Trim(builder.String(), "_")
}

func inputFromRow(row []string, columns headerMap) Input {
	return Input{
		FullName:          cell(row, columns.fullName),
		NISN:              cell(row, columns.nisn),
		ParticipantNumber: cell(row, columns.participantNumber),
		ClassName:         cell(row, columns.className),
	}
}

func cell(row []string, column int) string {
	if column < 0 || column >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[column])
}

func blankRow(row []string) bool {
	for _, value := range row {
		if strings.TrimSpace(value) != "" {
			return false
		}
	}
	return true
}
