package pages

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"time"
)

// errArchiveOverLimit stops building an archive the moment it outgrows the
// one-request body limit.
var errArchiveOverLimit = errors.New("pages: the archive is over the one-request limit")

// cappedBuffer is a buffer that refuses to grow past its limit.
type cappedBuffer struct {
	bytes.Buffer
	limit int64
}

func (buffer *cappedBuffer) Write(chunk []byte) (int, error) {
	if int64(buffer.Len()+len(chunk)) > buffer.limit {
		return 0, errArchiveOverLimit
	}
	return buffer.Buffer.Write(chunk)
}

// archiveModTime is every entry's modification time: the platform does not
// read it, and a fixed one keeps the archive the same for the same files.
var archiveModTime = time.Unix(0, 0).UTC()

// buildArchive answers the bundle as one gzipped tar when it fits the
// one-request limits, and fits=false when it needs the manifest path: a file
// or the expanded total over the inline limits, or a compressed archive over
// the body limit.
func buildArchive(bundle *Bundle, limits Limits) (archive []byte, fits bool, buildError error) {
	if bundle.TotalBytes > limits.InlineExpandedBytes {
		return nil, false, nil
	}
	for _, file := range bundle.Files {
		if file.SizeBytes > limits.InlineFileBytes {
			return nil, false, nil
		}
	}
	buffer := &cappedBuffer{limit: limits.InlineArchiveBytes}
	gzipWriter := gzip.NewWriter(buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	for _, file := range bundle.Files {
		if writeError := writeArchiveEntry(tarWriter, file); writeError != nil {
			if errors.Is(writeError, errArchiveOverLimit) {
				return nil, false, nil
			}
			return nil, false, writeError
		}
	}
	if closeError := tarWriter.Close(); closeError != nil {
		if errors.Is(closeError, errArchiveOverLimit) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("build the archive: %w", closeError)
	}
	if closeError := gzipWriter.Close(); closeError != nil {
		if errors.Is(closeError, errArchiveOverLimit) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("build the archive: %w", closeError)
	}
	return buffer.Bytes(), true, nil
}

// writeArchiveEntry writes one file, refusing one whose size changed since
// it was hashed: the platform would store bytes the manifest did not hash.
func writeArchiveEntry(tarWriter *tar.Writer, file File) error {
	header := &tar.Header{Name: file.Path, Mode: 0o644, Size: file.SizeBytes, Typeflag: tar.TypeReg,
		ModTime: archiveModTime}
	if headerError := tarWriter.WriteHeader(header); headerError != nil {
		return fmt.Errorf("archive %q: %w", file.Path, headerError)
	}
	reader, openError := file.open()
	if openError != nil {
		return fmt.Errorf("read %q: %w", file.Path, openError)
	}
	defer func() { _ = reader.Close() }()
	written, copyError := io.CopyN(tarWriter, reader, file.SizeBytes)
	if copyError != nil && !errors.Is(copyError, io.EOF) {
		return fmt.Errorf("archive %q: %w", file.Path, copyError)
	}
	if written != file.SizeBytes {
		return fmt.Errorf("%q changed while it was being deployed: deploy again", file.Path)
	}
	return nil
}
