package export

import "io/fs"

// FailWriteAt makes the n-th bundle file write from now on (counting from 1) fail with err, so the tests of either
// front end can check WriteBundle's rollback. Call the returned func to restore; not safe for parallel tests.
func FailWriteAt(n int, err error) (restore func()) {
	prev, calls := writeFile, 0
	writeFile = func(path string, data []byte, mode fs.FileMode, overwrite bool) error {
		calls++
		if calls == n {
			return err
		}
		return prev(path, data, mode, overwrite)
	}
	return func() { writeFile = prev }
}
