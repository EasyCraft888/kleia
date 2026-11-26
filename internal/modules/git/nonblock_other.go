//go:build !unix

package git

// openNonBlocking is nothing where a FIFO cannot be made in a folder.
const openNonBlocking = 0
