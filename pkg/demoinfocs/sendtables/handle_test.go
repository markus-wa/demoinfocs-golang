package sendtables

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHandle(t *testing.T) {
	tests := []struct {
		name      string
		handle    Handle
		entityID  int
		serialNum int
	}{
		{name: "zero", handle: 0, entityID: 0, serialNum: 0},
		{name: "index only", handle: 3000, entityID: 3000, serialNum: 0},
		{name: "index and serial", handle: 5<<14 | 7, entityID: 7, serialNum: 5},
		{name: "invalid", handle: 0xFFFFFF, entityID: -1, serialNum: 1023},
		{name: "highest index with another serial", handle: 5<<14 | 0x3FFF, entityID: 16383, serialNum: 5},
		{name: "wider than 24 bits", handle: 0xFFFFFFFF, entityID: 16383, serialNum: 0x3FFFF},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.entityID, tc.handle.EntityID())
			assert.Equal(t, tc.serialNum, tc.handle.SerialNum())
		})
	}
}

func TestPropertyValue_Handle(t *testing.T) {
	assert.Equal(t, Handle(5<<14|7), PropertyValue{Any: uint64(5<<14 | 7)}.Handle())
}
