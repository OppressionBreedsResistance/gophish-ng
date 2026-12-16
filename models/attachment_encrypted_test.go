package models

import (
	"bytes"
	"encoding/base64"
	"io/ioutil"

	yzip "github.com/yeka/zip"
	"gopkg.in/check.v1"
)

// buildEncryptedZip returns the bytes of a single-entry ZIP whose only file is
// encrypted with the given password, using the same writer path the production
// code uses when it re-encrypts an archive.
func buildEncryptedZip(c *check.C, name, password, contents string) []byte {
	buf := new(bytes.Buffer)
	w := yzip.NewWriter(buf)
	fh := yzip.FileHeader{Name: name, Method: yzip.Deflate}
	fh.SetPassword(password)
	fh.SetEncryptionMethod(yzip.StandardEncryption)
	f, err := w.CreateHeader(&fh)
	c.Assert(err, check.Equals, nil)
	_, err = f.Write([]byte(contents))
	c.Assert(err, check.Equals, nil)
	c.Assert(w.Close(), check.Equals, nil)
	return buf.Bytes()
}

// A ZIP attachment that is encrypted but has no configured password must be sent
// through untouched rather than panicking. Previously ApplyTemplate skipped
// SetPassword and then called Open() on the encrypted entry, which nil-derefs in
// yeka/zip, crashing the mailer goroutine and taking the server down.
func (s *ModelsSuite) TestEncryptedZipAttachmentWithoutPassword(c *check.C) {
	original := buildEncryptedZip(c, "secret.txt", "s3cret", "hello {{.FirstName}}")

	a := Attachment{
		Content: base64.StdEncoding.EncodeToString(original),
		Name:    "secret.zip",
		// Password intentionally left empty: the operator did not store the key.
	}
	ptx := PhishingTemplateContext{
		BaseRecipient: BaseRecipient{FirstName: "Foo", Email: "foo@bar.com"},
	}

	r, err := a.ApplyTemplate(ptx)
	c.Assert(err, check.Equals, nil)

	out, err := ioutil.ReadAll(r)
	c.Assert(err, check.Equals, nil)
	// The archive is returned byte-for-byte and marked vanilla so later sends skip it.
	c.Assert(out, check.DeepEquals, original)
	c.Assert(a.vanillaFile, check.Equals, true)
}

// With the correct password configured, an encrypted ZIP is still opened and its
// text entries templated as usual (the guard must not change the happy path).
func (s *ModelsSuite) TestEncryptedZipAttachmentWithPassword(c *check.C) {
	const password = "s3cret"
	original := buildEncryptedZip(c, "note.txt", password, "hello {{.FirstName}}")

	a := Attachment{
		Content:  base64.StdEncoding.EncodeToString(original),
		Name:     "secret.zip",
		Password: password,
	}
	ptx := PhishingTemplateContext{
		BaseRecipient: BaseRecipient{FirstName: "Foo", Email: "foo@bar.com"},
	}

	r, err := a.ApplyTemplate(ptx)
	c.Assert(err, check.Equals, nil)
	c.Assert(a.vanillaFile, check.Equals, false)

	// Decrypt the produced archive with the same password and confirm templating.
	out, err := ioutil.ReadAll(r)
	c.Assert(err, check.Equals, nil)
	zr, err := yzip.NewReader(bytes.NewReader(out), int64(len(out)))
	c.Assert(err, check.Equals, nil)
	c.Assert(len(zr.File), check.Equals, 1)
	zf := zr.File[0]
	if zf.IsEncrypted() {
		zf.SetPassword(password)
	}
	rc, err := zf.Open()
	c.Assert(err, check.Equals, nil)
	body, err := ioutil.ReadAll(rc)
	rc.Close()
	c.Assert(err, check.Equals, nil)
	c.Assert(string(body), check.Equals, "hello Foo")
}
