package demoinfocs

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	events "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/stfake"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// Account IDs are unsigned, but the message has them as int32: from 2^31 they arrive negative.
func TestServerRankUpdate_AccountIDFrom2Pow31(t *testing.T) {
	p, _ := newIdentityTestParser(t)
	stfake.Create(newFakeController(p, 1, 76561200107749381, "name"))

	var got []events.RankUpdate

	p.On(func(e events.RankUpdate) { got = append(got, e) })

	p.handleServerRankUpdate(&msg.CCSUsrMsg_ServerRankUpdate{
		RankUpdate: []*msg.CCSUsrMsg_ServerRankUpdate_RankUpdate{{
			AccountId: proto.Int32(-2147483643),
			RankOld:   proto.Int32(10),
			RankNew:   proto.Int32(11),
		}},
	})

	require.Len(t, got, 1)
	assert.Equal(t, uint32(2147483653), got[0].SteamID32)
	assert.Equal(t, uint64(76561200107749381), got[0].SteamID64())
	assert.Same(t, p.gameState.playersByEntityID[1], got[0].Player)
}

func TestServerRankUpdate_UnknownPlayerWarns(t *testing.T) {
	p, _ := newIdentityTestParser(t)

	var warns []events.ParserWarn

	p.On(func(e events.ParserWarn) { warns = append(warns, e) })

	ignoreUnassertPanic(t, func() {
		p.handleServerRankUpdate(&msg.CCSUsrMsg_ServerRankUpdate{
			RankUpdate: []*msg.CCSUsrMsg_ServerRankUpdate_RankUpdate{{AccountId: proto.Int32(1)}},
		})
	})

	require.Len(t, warns, 1)
	assert.Equal(t, events.WarnTypeRankUpdateUnknownPlayer, warns[0].Type)
}

func TestSayText2_UnknownMsgNameWarns(t *testing.T) {
	p := newParser()

	var warns []events.ParserWarn

	p.On(func(e events.ParserWarn) { warns = append(warns, e) })

	ignoreUnassertPanic(t, func() {
		p.handleMessageSayText2(&msg.CUserMessageSayText2{Messagename: proto.String("Not_A_Known_Chat_Message")})
	})

	require.Len(t, warns, 1)
	assert.Equal(t, events.WarnTypeUnknownSayText2MsgName, warns[0].Type)
}
