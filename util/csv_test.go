package util

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
)

func TestParseCSVReportsBrokenUploads(t *testing.T) {
	r, err := buildCSVRequest("Jan,Nowak,jan@example.com\n")
	if err != nil {
		t.Fatal(err)
	}
	whole, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	// The connection was lost: in the headers of the file, in the file and in
	// the end of the form
	for _, cut := range []int{40, 100, len(whole) - 80, len(whole) - 30} {
		body := io.MultiReader(bytes.NewReader(whole[:cut]), iotest.ErrReader(io.ErrUnexpectedEOF))
		broken, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1", body)
		broken.Header = r.Header
		if ts, err := ParseCSV(broken); err == nil {
			t.Errorf("cut at %d of %d: %d targets and no error", cut, len(whole), len(ts))
		}
	}
	for _, rows := range []string{"Jan,\"Nowak,jan@example.com\n", "Jan,No\"wak,jan@example.com\n"} {
		r, err := buildCSVRequest(rows)
		if err != nil {
			t.Fatal(err)
		}
		if ts, err := ParseCSV(r); err == nil {
			t.Errorf("%q: %v and no error", rows, ts)
		}
	}
}

func TestParseCSVKeepsPeopleApart(t *testing.T) {
	r, err := buildCSVRequest("Jan,Nowak,jan@example.com\nAnna,Lis,not an address\nPiotr\n,,ewa@example.com,extra\n")
	if err != nil {
		t.Fatal(err)
	}
	ts, err := ParseCSV(r)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, target := range ts {
		got = append(got, target.FirstName+"/"+target.LastName+"/"+target.Email)
	}
	if want := "Jan/Nowak/jan@example.com Piotr// //ewa@example.com"; strings.Join(got, " ") != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
