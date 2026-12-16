package debugutils

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"os"
	"sync/atomic"
)

func PrintBytesJson(data []byte) {
	jsonBytes, err := json.Marshal(jsontext.Value(data), jsontext.WithIndent("    "))
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error marshalling(PrintBytesJson) json data error:%q", err.Error())
	}
	fmt.Println(string(jsonBytes))
}

func PrintObjectJson(obj any) {
	jsonBytes, err := json.Marshal(obj, jsontext.WithIndent("    "))
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error marshalling(PrintObjectJson) json data error:%q", err.Error())
	}
	fmt.Println(string(jsonBytes))
}

func PrintReaderJson(r io.Reader) {
	dec := jsontext.NewDecoder(r)
	value, err := dec.ReadValue()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error reading(PrintReaderJson) json data error:%q", err.Error())
		return
	}

	value = value.Clone()

	err = value.Indent(jsontext.WithIndent("    "))
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error formatting(PrintReaderJson) json data error:%q", err.Error())
		return
	}

	fmt.Println(string(value))
}

func PrintTeeReaderJson(r io.Reader) (io.Reader, func()) {
	var buf bytes.Buffer

	reader := io.TeeReader(r, &buf)

	return reader, func() {
		fmt.Print("==== new body ======\n\n")
		PrintBytesJson(buf.Bytes())
		fmt.Print("==== body over ======\n\n")
	}
}

var fileCount atomic.Uint64

func PrintTeeSSE(r io.Reader) (io.Reader, func()) {
	var buf bytes.Buffer
	reader := io.TeeReader(r, &buf)
	return reader, func() {
		fileName := fmt.Sprintf("openai_debug_%03d.sse", fileCount.Add(1))
		fmt.Print("==== new sse ======\n\n")
		SaveBytes(buf.Bytes(), fileName)

		fmt.Print("==== sse over ======\n\n")
	}
}

func SaveBytes(dataBytes []byte, name string) {

	err := os.WriteFile(name, dataBytes, 0644)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error writing(PrintPersistence) json data error:%q", err.Error())
	}
}
