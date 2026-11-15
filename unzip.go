package ghru

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Unzip will decompress a zip archive, moving all files and folders
// within the zip file (src) to an output directory (dest).
func unzip(src string, dest string) ([]string, error) {
	var filenames []string

	// Total bytes written, to defend against decompression bombs
	var extracted int64

	r, err := zip.OpenReader(src)
	if err != nil {
		return filenames, err
	}
	defer func() { _ = r.Close() }()

	for _, f := range r.File {

		// Store filename/path for returning and using later on
		filePath := filepath.Join(dest, filepath.Clean(f.Name))

		// A directory entry for the destination itself (eg: "./") is harmless, the
		// destination already exists. Anything else resolving to it is rejected below.
		if f.FileInfo().IsDir() && filePath == filepath.Clean(dest) {
			continue
		}

		// Check for ZipSlip vulnerability: Ensure the file path is within the destination directory.
		// More Info: http://bit.ly/2MsjAWE
		if !strings.HasPrefix(filePath, filepath.Clean(dest)+string(os.PathSeparator)) {
			return filenames, fmt.Errorf("%s: illegal file path", filePath)
		}

		filenames = append(filenames, filePath)

		if f.FileInfo().IsDir() {
			// Make Folder
			if err := os.MkdirAll(filePath, os.ModePerm); /* #nosec */ err != nil {
				return filenames, fmt.Errorf("failed to create directory %s: %w", filePath, err)
			}
			continue
		}

		// Make File
		if err = os.MkdirAll(filepath.Dir(filePath), os.ModePerm); /* #nosec */ err != nil {
			return filenames, err
		}

		outFile, err := os.OpenFile(filepath.Clean(filePath), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
		if err != nil {
			return filenames, err
		}

		rc, err := f.Open()
		if err != nil {
			_ = outFile.Close()
			return filenames, err
		}

		// Copy at most the remaining budget plus one byte, to detect an oversized archive
		remaining := maxExtractedSize - extracted
		n, err := io.Copy(outFile, io.LimitReader(rc, remaining+1)) // #nosec - file is streamed from zip to file
		extracted += n
		if err == nil && extracted > maxExtractedSize {
			err = fmt.Errorf("archive exceeds the extraction limit of %d bytes", maxExtractedSize)
		}

		// Close the file without defer to close before next iteration of loop
		// Preserve the io.Copy error; only overwrite with close errors if copy succeeded.
		if closeErr := outFile.Close(); closeErr != nil && err == nil {
			err = closeErr
		}

		if closeErr := rc.Close(); closeErr != nil && err == nil {
			err = closeErr
		}

		if err != nil {
			return filenames, err
		}
	}

	return filenames, nil
}
