package mongo

import "bytes"

type bytesBuf struct{ b []byte }

func (w *bytesBuf) Write(p []byte) (int, error) { w.b = append(w.b, p...); return len(p), nil }

func bytesReader(b []byte) *bytes.Reader { return bytes.NewReader(b) }
