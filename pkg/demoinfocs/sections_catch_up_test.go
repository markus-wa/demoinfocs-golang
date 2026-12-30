package demoinfocs

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	msg "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

func TestCatchUpMsgs(t *testing.T) {
	setConVar := nested(t, int32(msg.NET_Messages_net_SetConVar), &msg.CNETMsg_SetConVar{})
	createStringTable := nested(t, int32(msg.SVC_Messages_svc_CreateStringTable), &msg.CSVCMsg_CreateStringTable{})
	serverInfo := nested(t, int32(msg.SVC_Messages_svc_ServerInfo), &msg.CSVCMsg_ServerInfo{})
	brokenSetConVar := nestedMessage{t: int32(msg.NET_Messages_net_SetConVar), data: []byte{0xff}}

	encrypted := func(typ int32, m proto.Message) nestedMessage {
		return nested(t, int32(msg.SVC_Messages_svc_EncryptedData), &msg.CSVCMsg_EncryptedData{
			Encrypted: encryptNetMessage(testDecryptionKey, innerNetMessage(t, int(typ), m, -1)),
			KeyType:   proto.Int32(encryptedNetMessageKeyType),
		})
	}

	packet := func(data []byte) []byte {
		return mustMarshal(t, &msg.CDemoPacket{Data: data})
	}

	cases := []struct {
		name       string
		cmd        msg.EDemoCommands
		data       []byte
		wantTypes  []string
		wantBroken bool
	}{
		{
			name:      "catch-up messages in the order they're handled",
			cmd:       msg.EDemoCommands_DEM_Packet,
			data:      packet(packetData(setConVar, createStringTable)),
			wantTypes: []string{"*msg.CSVCMsg_CreateStringTable", "*msg.CNETMsg_SetConVar"},
		},
		{
			name:       "packet that isn't a CDemoPacket",
			cmd:        msg.EDemoCommands_DEM_Packet,
			data:       []byte{0xff},
			wantBroken: true,
		},
		{
			name:       "net-message past the end",
			cmd:        msg.EDemoCommands_DEM_Packet,
			data:       packet(packetData(nestedMessage{t: int32(msg.NET_Messages_net_SetConVar), size: proto.Uint32(1)})),
			wantBroken: true,
		},
		{
			name:       "server info is a barrier",
			cmd:        msg.EDemoCommands_DEM_Packet,
			data:       packet(packetData(setConVar, serverInfo)),
			wantBroken: true,
		},
		{
			name:       "catch-up message that can't be decoded",
			cmd:        msg.EDemoCommands_DEM_Packet,
			data:       packet(packetData(brokenSetConVar)),
			wantBroken: true,
		},
		{
			name:      "encrypted catch-up message",
			cmd:       msg.EDemoCommands_DEM_Packet,
			data:      packet(packetData(encrypted(int32(msg.NET_Messages_net_SetConVar), &msg.CNETMsg_SetConVar{}))),
			wantTypes: []string{"*msg.CSVCMsg_EncryptedData"},
		},
		{
			name: "encrypted other message",
			cmd:  msg.EDemoCommands_DEM_Packet,
			data: packet(packetData(encrypted(int32(msg.EBaseUserMessages_UM_SayText2), &msg.CUserMessageSayText2{}))),
		},
		{
			name:       "encrypted barrier",
			cmd:        msg.EDemoCommands_DEM_Packet,
			data:       packet(packetData(encrypted(int32(msg.SVC_Messages_svc_ServerInfo), &msg.CSVCMsg_ServerInfo{}))),
			wantBroken: true,
		},
		{
			name:      "string tables",
			cmd:       msg.EDemoCommands_DEM_StringTables,
			data:      mustMarshal(t, &msg.CDemoStringTables{}),
			wantTypes: []string{"*msg.CDemoStringTables"},
		},
		{
			name:       "string tables that can't be decoded",
			cmd:        msg.EDemoCommands_DEM_StringTables,
			data:       []byte{0xff},
			wantBroken: true,
		},
		{
			name: "frame without catch-up messages",
			cmd:  msg.EDemoCommands_DEM_SyncTick,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := NewParser(rand.Reader, WithNetMessageDecryptionKey(testDecryptionKey))

			msgs, broken := p.catchUpMsgs(frameHead{cmd: c.cmd, tick: 1}, c.data, nil)

			assert.Equal(t, c.wantBroken, broken)

			var types []string

			for _, m := range msgs {
				types = append(types, fmt.Sprintf("%T", m.msg))
			}

			assert.Equal(t, c.wantTypes, types)
		})
	}
}

func TestReadFrameHeader_Truncated(t *testing.T) {
	for _, b := range [][]byte{{}, {0x07}, {0x07, 0x01}} {
		_, ok := readFrameHeader(bufio.NewReader(bytes.NewReader(b)))
		require.False(t, ok, "% x", b)
	}
}
