package ytdl

import (
	"os"

	log "github.com/sirupsen/logrus"
)

// tempFile is the io.ReadCloser YoutubeDl.Download returns: an open file in a private temporary
// directory. Its Close removes that whole directory in addition to closing the file handle, so
// callers that just defer/call Close() don't need to separately track and clean up the download's
// staging directory.
type tempFile struct {
	*os.File
	dir string
}

// Close closes the underlying file and removes its containing temporary directory. A failure to
// remove the directory is logged rather than returned, so it never masks a real error closing the
// file handle (the more important half of Close's contract for callers, e.g. before renaming or
// reading the file elsewhere).
func (f *tempFile) Close() error {
	err := f.File.Close()
	err1 := os.RemoveAll(f.dir)
	if err1 != nil {
		log.Errorf("could not remove temp dir: %v", err1)
	}
	return err
}
