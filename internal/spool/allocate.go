package spool

import "os"

// Some filesystems do not implement native preallocation.
func allocateByWrite(file *os.File, size int64) error {
	zeroes := make([]byte, 1<<20)
	for offset := int64(0); offset < size; {
		chunk := zeroes[:min(int64(len(zeroes)), size-offset)]
		if _, err := file.WriteAt(chunk, offset); err != nil {
			return err
		}
		offset += int64(len(chunk))
	}
	return nil
}
