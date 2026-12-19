package backup

// LikeOwner does nothing on Windows: a file takes the permissions of the folder it is made in.
func LikeOwner(path, data string) {}
