package transfer

import "testing"

func TestShouldCompress(t *testing.T) {
	tests := []struct {
		filename string
		want     bool
	}{
		{"readme.txt", true},
		{"config.json", true},
		{"main.go", true},
		{"style.css", true},
		{"photo.jpg", false},
		{"video.mp4", false},
		{"archive.zip", false},
		{"backup.tar.gz", false},
		{"song.mp3", false},
		{"data.csv", true},
		{"notes.md", true},
		{"binary.exe", false},
		{"unknown.xyz", false},
	}

	for _, tt := range tests {
		got := ShouldCompress(tt.filename)
		if got != tt.want {
			t.Errorf("ShouldCompress(%q) = %v, want %v", tt.filename, got, tt.want)
		}
	}
}
