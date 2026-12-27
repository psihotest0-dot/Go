package ingest

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestTheUnreadPartsAreNamedShortly(t *testing.T) {
	var none *Unread
	none.addPages([]int{1}) // an extraction nobody asked
	assert.Empty(t, none.Text())
	assert.Empty(t, new(Unread).Text())

	var one Unread
	one.addPages([]int{7})
	assert.Equal(t, "страница 7", one.Text())

	var u Unread
	u.addPages([]int{46, 12, 45, 47, 3}) // the workers finish in any order
	u.addChapter("OEBPS/ch3.xhtml")
	u.addSheet("Данни")
	u.addSheet("Разходи  2026")
	assert.Equal(t, "страници 3, 12, 45-47; глава „OEBPS/ch3.xhtml“; листове „Данни“, „Разходи 2026“", u.Text())

	var many Unread
	for p := range 40 {
		many.addPages([]int{1 + 2*p})
	}
	assert.True(t, strings.HasSuffix(many.Text(), ", 37, 39 и още (общо 40)"), many.Text())
}

func TestAPageThatIsNotRecognisedIsNamed(t *testing.T) {
	e := pdfWithFakeOCR(t, 3, func(_ context.Context, page int) (string, error) {
		if page == 2 || page == 5 || page == 6 {
			return "", errors.New("tesseract broke on this page")
		}
		return pageText(page), nil
	})
	var u Unread
	text, err := e.Extract(WithUnread(context.Background(), &u), bytes.NewReader(blankPagesPDF(8)))
	require.NoError(t, err, "the rest of the book is worth having")
	assert.Contains(t, text, pageText(8))
	assert.Equal(t, "страници 2, 5-6", u.Text())
}

// damagedZip packs the entries without compression and breaks a byte of one, which its checksum tells of.
func damagedZip(t *testing.T, names []string, content map[string]string, damaged string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range names {
		f, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		require.NoError(t, err)
		_, err = io.WriteString(f, content[name])
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	raw := buf.Bytes()
	at := bytes.Index(raw, []byte(content[damaged]))
	require.Positive(t, at)
	raw[at+len(content[damaged])/2] ^= 1
	return raw
}

func TestAChapterThatCannotBeReadIsNamed(t *testing.T) {
	names := []string{"one.xhtml", "two.xhtml", "three.xhtml"}
	raw := damagedZip(t, names, map[string]string{
		"one.xhtml":   "<html><body><p>Първа глава</p></body></html>",
		"two.xhtml":   "<html><body><p>Втора глава, която е повредена</p></body></html>",
		"three.xhtml": "<html><body><p>Трета глава</p></body></html>",
	}, "two.xhtml")
	var u Unread
	text, err := NewEPUBExtractor().Extract(WithUnread(context.Background(), &u), bytes.NewReader(raw))
	require.NoError(t, err)
	assert.Contains(t, text, "Трета глава")
	assert.Equal(t, "глава „two.xhtml“", u.Text())
}

func TestASheetThatCannotBeReadIsNamed(t *testing.T) {
	book := excelize.NewFile()
	require.NoError(t, book.SetCellValue("Sheet1", "A1", "Първи лист"))
	_, err := book.NewSheet("Данни")
	require.NoError(t, err)
	require.NoError(t, book.SetCellValue("Данни", "A1", "Втори лист"))
	var good bytes.Buffer
	require.NoError(t, book.Write(&good))
	require.NoError(t, book.Close())

	// The same workbook with a row past the last possible one in its second sheet.
	r, err := zip.NewReader(bytes.NewReader(good.Bytes()), int64(good.Len()))
	require.NoError(t, err)
	var broken bytes.Buffer
	w := zip.NewWriter(&broken)
	for _, f := range r.File {
		in, err := f.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(in)
		require.NoError(t, err)
		if f.Name == "xl/worksheets/sheet2.xml" {
			require.Contains(t, string(data), `<row r="1"`)
			data = bytes.Replace(data, []byte(`<row r="1"`), []byte(`<row r="9999999"`), 1)
		}
		out, err := w.Create(f.Name)
		require.NoError(t, err)
		_, err = out.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())

	var u Unread
	text, err := NewXLSXExtractor().Extract(WithUnread(context.Background(), &u), &broken)
	require.NoError(t, err)
	assert.Contains(t, text, "Първи лист")
	assert.Equal(t, "лист „Данни“", u.Text())
}
