package utils

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"reflect"
	"testing"
)

func TestSerializeInputArgsSortsIndexesAndIncludesIndexZero(t *testing.T) {
	args, err := serializeInputArgs(
		map[int]int64{2: 30, 0: 10},
		map[int][]byte{3: []byte("last"), 1: []byte("middle")},
	)
	if err != nil {
		t.Fatalf("serializeInputArgs() error = %v", err)
	}

	want := []string{
		"--int", "10",
		"--int", "30",
		"--byte", "6d6964646c65",
		"--byte", "6c617374",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("serializeInputArgs() = %v, want %v", args, want)
	}
}

func TestSerializeInputArgsRejectsInvalidIndexes(t *testing.T) {
	tests := []struct {
		name string
		ints map[int]int64
		data map[int][]byte
	}{
		{name: "negative integer index", ints: map[int]int64{-1: 1}},
		{name: "negative bytes index", data: map[int][]byte{-1: []byte("x")}},
		{name: "conflicting index", ints: map[int]int64{0: 1}, data: map[int][]byte{0: []byte("x")}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := serializeInputArgs(tt.ints, tt.data); err == nil {
				t.Fatal("serializeInputArgs() error = nil, want invalid index error")
			}
		})
	}
}

func TestSerializeSP1outputRejectsDeclaredLengthBeyondAvailableInput(t *testing.T) {
	var raw bytes.Buffer
	raw.WriteByte(TypeList)
	if err := binary.Write(&raw, binary.LittleEndian, ^uint32(0)); err != nil {
		t.Fatal(err)
	}

	if _, err := SerializeSP1output(hex.EncodeToString(raw.Bytes())); err == nil {
		t.Fatal("SerializeSP1output() accepted a list length larger than its input")
	}
}
