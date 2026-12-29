package models

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"io/ioutil"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	yzip "github.com/yeka/zip"
)

// Attachment contains the fields and methods for
// an email attachment
type Attachment struct {
	Id          int64  `json:"-"`
	TemplateId  int64  `json:"-"`
	Content     string `json:"content"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Password    string `json:"password"`
	vanillaFile bool   // Vanilla file has no template variables
}

// templatableExtensions lists the file extensions whose contents are treated as
// text and run through the template engine. The same set is used for standalone
// attachments and for files found inside a .zip archive, so a payload behaves
// identically whether or not it has been zipped.
var templatableExtensions = map[string]bool{
	".txt":  true,
	".html": true,
	".htm":  true,
	".ics":  true,
	".ps1":  true,
	".bat":  true,
	".pdf":  true,
	".js":   true,
	".vbs":  true,
	".hta":  true,
	".xml":  true,
	".rels": true,
}

// maxUnpacked is how large the files in an archive can be together. Unpacking
// is done in memory, and a small archive can contain a lot.
const maxUnpacked = 100 << 20

var errArchiveSize = fmt.Errorf("the files in the archive are larger than %d MB together", maxUnpacked>>20)

// unpackBudget is how much can still be unpacked from an archive.
type unpackBudget int

func (b *unpackBudget) take(n int) error {
	if *b -= unpackBudget(n); *b < 0 {
		return errArchiveSize
	}
	return nil
}

func (b *unpackBudget) read(r io.Reader) ([]byte, error) {
	// The size that an archive states may be wrong
	contents, err := io.ReadAll(io.LimitReader(r, int64(*b)+1))
	if err != nil {
		return nil, err
	}
	return contents, b.take(len(contents))
}

// isTemplatable reports whether the phishing template should be applied to a file
// with the given extension.
func isTemplatable(fileExtension string) bool {
	return templatableExtensions[strings.ToLower(fileExtension)]
}

// Validate ensures that the provided attachment uses the supported template variables correctly.
func (a Attachment) Validate() error {
	vc := ValidationContext{
		FromAddress: "foo@bar.com",
		BaseURL:     "http://example.com",
	}
	td := Result{
		BaseRecipient: BaseRecipient{
			Email:     "foo@bar.com",
			FirstName: "Foo",
			LastName:  "Bar",
			Position:  "Test",
		},
		RId: "123456",
	}
	ptx, err := NewPhishingTemplateContext(vc, td.BaseRecipient, td.RId)
	if err != nil {
		return err
	}
	_, err = a.ApplyTemplate(ptx)
	return err
}

// ApplyTemplate parses different attachment files and applies the supplied phishing template.
func (a *Attachment) ApplyTemplate(ptx PhishingTemplateContext) (reader io.Reader, err error) {
	// Guard against panics raised while processing an attachment (for example a
	// malformed or encrypted archive handled by a third-party library). Without
	// this, a single bad attachment would crash the mailer goroutine and take
	// the whole server down instead of failing just that one send.
	defer func() {
		if r := recover(); r != nil {
			reader = nil
			err = fmt.Errorf("recovered from panic while applying template to attachment %q: %v", a.Name, r)
		}
	}()

	decodedAttachment := base64.NewDecoder(base64.StdEncoding, strings.NewReader(a.Content))

	// If we've already determined there are no template variables in this attachment return it immediately
	if a.vanillaFile == true {
		return decodedAttachment, nil
	}

	// Decided to use the file extension rather than the content type, as there seems to be quite
	//  a bit of variability with types. e.g sometimes a Word docx file would have:
	//   "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	fileExtension := filepath.Ext(a.Name)

	switch fileExtension {

	case ".docx", ".docm", ".pptx", ".xlsx", ".xlsm":
		// Most modern office formats are xml based and can be unarchived.
		// .docm and .xlsm files are comprised of xml, and a binary blob for the macro code

		// Zip archives require random access for reading, so it's hard to stream bytes. Solution seems to be to use a buffer.
		// See https://stackoverflow.com/questions/16946978/how-to-unzip-io-readcloser
		b := new(bytes.Buffer)
		b.ReadFrom(decodedAttachment)
		zipReader, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len())) // Create a new zip reader from the file

		if err != nil {
			return nil, err
		}

		newZipArchive := new(bytes.Buffer)
		zipWriter := zip.NewWriter(newZipArchive) // For writing the new archive

		// i. Read each file from the Word document archive
		// ii. Apply the template to it
		// iii. Add the templated content to a new zip Word archive
		a.vanillaFile = true
		budget := unpackBudget(maxUnpacked)
		for _, zipFile := range zipReader.File {
			ff, err := zipFile.Open()
			if err != nil {
				return nil, err
			}
			defer ff.Close()
			contents, err := budget.read(ff)
			if err != nil {
				return nil, err
			}
			subFileExtension := filepath.Ext(zipFile.Name)
			var tFile string
			if subFileExtension == ".xml" || subFileExtension == ".rels" || subFileExtension == ".pdf" { // Ignore other files, e.g binary ones and images
				// First we look for instances where Word has URL escaped our template variables. This seems to happen when inserting a remote image, converting {{.Foo}} to %7b%7b.foo%7d%7d.
				// See https://stackoverflow.com/questions/68287630/disable-url-encoding-for-includepicture-in-microsoft-word
				rx, _ := regexp.Compile("%7b%7b.([a-zA-Z]+)%7d%7d")
				contents := rx.ReplaceAllFunc(contents, func(m []byte) []byte {
					d, err := url.QueryUnescape(string(m))
					if err != nil {
						return m
					}
					return []byte(d)
				})

				// For each file apply the template.
				tFile, err = ExecuteTemplate(string(contents), ptx)
				if err != nil {
					zipWriter.Close() // Don't use defer when writing files https://www.joeshaw.org/dont-defer-close-on-writable-files/
					return nil, err
				}
				if err = budget.take(max(0, len(tFile)-len(contents))); err != nil {
					_ = zipWriter.Close()
					return nil, err
				}
				// Check if the subfile changed. We only need this to be set once to know in the future to check the 'parent' file
				if tFile != string(contents) {
					a.vanillaFile = false
				}
			} else {
				tFile = string(contents) // Could move this to the declaration of tFile, but might be confusing to read
			}
			// Write new Word archive
			newZipFile, err := zipWriter.Create(zipFile.Name)
			if err != nil {
				zipWriter.Close() // Don't use defer when writing files https://www.joeshaw.org/dont-defer-close-on-writable-files/
				return nil, err
			}
			_, err = newZipFile.Write([]byte(tFile))
			if err != nil {
				zipWriter.Close()
				return nil, err
			}
		}
		zipWriter.Close()
		return bytes.NewReader(newZipArchive.Bytes()), err

	case ".zip":
		b := new(bytes.Buffer)
		b.ReadFrom(decodedAttachment)
		yzipReader, err := yzip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		if err != nil {
			return nil, err
		}

		type zipEntry struct {
			name          string
			contents      []byte
			externalAttrs uint32
			modifiedTime  uint16
			modifiedDate  uint16
		}
		var entries []zipEntry
		a.vanillaFile = true
		budget := unpackBudget(maxUnpacked)
		for _, zipFile := range yzipReader.File {
			if zipFile.FileInfo().IsDir() {
				continue // skip directory entries
			}
			if zipFile.IsEncrypted() {
				if a.Password == "" {
					// The archive is encrypted but no password is configured, so we
					// cannot read (and therefore cannot re-template) its contents.
					// Calling Open() on an encrypted entry without a password panics
					// (nil dereference) in the underlying zip library, so instead we
					// send the original archive through untouched.
					a.vanillaFile = true
					return bytes.NewReader(b.Bytes()), nil
				}
				zipFile.SetPassword(a.Password)
			}
			ff, err := zipFile.Open()
			if err != nil {
				return nil, err
			}
			contents, readErr := budget.read(ff)
			ff.Close()
			if readErr != nil {
				return nil, readErr
			}

			subFileExtension := filepath.Ext(zipFile.Name)
			var tFile string
			if isTemplatable(subFileExtension) {
				tFile, err = ExecuteTemplate(string(contents), ptx)
				if err != nil {
					return nil, err
				}
				if err = budget.take(max(0, len(tFile)-len(contents))); err != nil {
					return nil, err
				}
				if tFile != string(contents) {
					a.vanillaFile = false
				}
			} else {
				tFile = string(contents)
			}
			entries = append(entries, zipEntry{
				name:          zipFile.Name,
				contents:      []byte(tFile),
				externalAttrs: zipFile.ExternalAttrs,
				modifiedTime:  zipFile.ModifiedTime,
				modifiedDate:  zipFile.ModifiedDate,
			})
		}

		// ZipCrypto: yeka/zip handles it correctly (no ReaderVersion issue) and preserves ExternalAttrs.
		newZipArchive := new(bytes.Buffer)
		yzipWriter := yzip.NewWriter(newZipArchive)
		for _, entry := range entries {
			fh := yzip.FileHeader{
				Name:          entry.name,
				Method:        yzip.Deflate,
				ExternalAttrs: entry.externalAttrs,
				ModifiedTime:  entry.modifiedTime,
				ModifiedDate:  entry.modifiedDate,
			}
			if a.Password != "" {
				// ZipCrypto re-encryption via yeka/zip
				fh.SetPassword(a.Password)
				fh.SetEncryptionMethod(yzip.StandardEncryption)
			}
			newZipFile, err := yzipWriter.CreateHeader(&fh)
			if err != nil {
				yzipWriter.Close()
				return nil, err
			}
			if _, err = newZipFile.Write(entry.contents); err != nil {
				yzipWriter.Close()
				return nil, err
			}
		}
		yzipWriter.Close()
		return bytes.NewReader(newZipArchive.Bytes()), nil

	default:
		if !isTemplatable(fileExtension) {
			return decodedAttachment, nil // Anything else is sent through untouched
		}
		b, err := ioutil.ReadAll(decodedAttachment)
		if err != nil {
			return nil, err
		}
		processedAttachment, err := ExecuteTemplate(string(b), ptx)
		if err != nil {
			return nil, err
		}
		if processedAttachment == string(b) {
			a.vanillaFile = true
		}
		return strings.NewReader(processedAttachment), nil
	}

}
