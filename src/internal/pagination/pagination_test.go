package pagination

import (
	"fmt"
	"testing"
)

func ids(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("id-%02d", i)
	}
	return out
}

func id(s string) string { return s }

func TestNormalizePageSize(t *testing.T) {
	tests := []struct {
		in      int
		want    int
		wantErr bool
	}{
		{0, DefaultPageSize, false},
		{1, 1, false},
		{100, 100, false},
		{101, 0, true},
		{-1, 0, true},
	}
	for _, tt := range tests {
		got, err := NormalizePageSize(tt.in)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("NormalizePageSize(%d) = %d, %v", tt.in, got, err)
		}
		if err != nil && !IsValidationError(err) {
			t.Errorf("want ValidationError, got %T", err)
		}
	}
}

func TestDecodeTokenInvalid(t *testing.T) {
	fp := Fingerprint("x")
	tests := []struct{ name, token string }{
		{"not base64", "!!!"},
		{"integer", "2"},
		{"base64 non json", "aGVsbG8"},
		{"negative offset", EncodeToken(-1, "", fp)},
		{"wrong fingerprint", EncodeToken(1, "k", Fingerprint("y"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := DecodeToken(tt.token, fp); !IsValidationError(err) {
				t.Errorf("err = %v, want validation error", err)
			}
		})
	}
	if o, k, err := DecodeToken("", fp); err != nil || o != 0 || k != "" {
		t.Errorf("empty token: %d %q %v", o, k, err)
	}
}

func TestTokenRoundTrip(t *testing.T) {
	fp := Fingerprint("a", "b")
	o, k, err := DecodeToken(EncodeToken(7, "abc", fp), fp)
	if err != nil || o != 7 || k != "abc" {
		t.Fatalf("got %d %q %v", o, k, err)
	}
	if Fingerprint("a", "b") == Fingerprint("ab") {
		t.Error("fingerprint must separate parts")
	}
}

func TestPaginate(t *testing.T) {
	tests := []struct {
		name      string
		n, size   int
		wantPages []int
	}{
		{"empty", 0, 5, []int{0}},
		{"exact fit", 4, 2, []int{2, 2}},
		{"remainder", 5, 2, []int{2, 2, 1}},
		{"single page", 3, 10, []int{3}},
		{"size one", 3, 1, []int{1, 1, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := ids(tt.n)
			token := ""
			var got []int
			var all []string
			for i := 0; i < 20; i++ {
				p, err := Paginate(items, tt.size, token, "fp", id)
				if err != nil {
					t.Fatal(err)
				}
				if p.Total != tt.n {
					t.Fatalf("total = %d", p.Total)
				}
				got = append(got, len(p.Items))
				all = append(all, p.Items...)
				if p.NextToken == "" {
					break
				}
				token = p.NextToken
			}
			if fmt.Sprint(got) != fmt.Sprint(tt.wantPages) {
				t.Errorf("pages = %v, want %v", got, tt.wantPages)
			}
			if tt.n > 0 && fmt.Sprint(all) != fmt.Sprint(items) {
				t.Errorf("items = %v", all)
			}
		})
	}
}

func TestPaginateErrors(t *testing.T) {
	if _, err := Paginate(ids(3), 101, "", "fp", id); !IsValidationError(err) {
		t.Errorf("page size: %v", err)
	}
	if _, err := Paginate(ids(3), 1, "junk", "fp", id); !IsValidationError(err) {
		t.Errorf("token: %v", err)
	}
	if _, err := Paginate(ids(3), 1, EncodeToken(1, "id-00", "other"), "fp", id); !IsValidationError(err) {
		t.Errorf("fingerprint: %v", err)
	}
}

func TestPaginateStableUnderConcurrentChanges(t *testing.T) {
	p, err := Paginate(ids(6), 2, "", "fp", id)
	if err != nil {
		t.Fatal(err)
	}
	// Last-seen item id-01 stays; earlier item id-00 is deleted.
	changed := []string{"id-01", "id-02", "id-03", "id-04", "id-05"}
	next, err := Paginate(changed, 2, p.NextToken, "fp", id)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(next.Items) != "[id-02 id-03]" {
		t.Errorf("items = %v", next.Items)
	}
	// Last-seen key vanished: falls back to the offset.
	gone := []string{"id-00", "id-02", "id-03", "id-04"}
	next, err = Paginate(gone, 2, p.NextToken, "fp", id)
	if err != nil || fmt.Sprint(next.Items) != "[id-03 id-04]" {
		t.Errorf("fallback items = %v err %v", next.Items, err)
	}
	// Offset beyond the end yields an empty page.
	next, _ = Paginate([]string{"a"}, 2, EncodeToken(10, "zz", "fp"), "fp", id)
	if len(next.Items) != 0 || next.NextToken != "" {
		t.Errorf("beyond end: %+v", next)
	}
}

func TestValidationErrorMessageAndDetection(t *testing.T) {
	err := NewValidationError("page_size", "must be positive")
	if got, want := err.Error(), "invalid page_size: must be positive"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if !IsValidationError(err) {
		t.Error("IsValidationError(direct) = false")
	}
	if !IsValidationError(fmt.Errorf("wrapped: %w", err)) {
		t.Error("IsValidationError(wrapped) = false")
	}
	if IsValidationError(fmt.Errorf("other")) {
		t.Error("IsValidationError(other) = true")
	}
}
