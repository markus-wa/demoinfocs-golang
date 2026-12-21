package demoinfocs

import (
	"embed"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/markus-wa/demoinfocs-golang/v6/internal/bitread"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/cs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

func (p *Parser) handleSendTables(msg *msg.CDemoSendTables) {
	if p.aborted() {
		return
	}

	err := p.stParser.ParsePacket(msg.Data)
	if err != nil {
		panic(fmt.Errorf("failed to unmarshal flattened serializer: %w", err))
	}
}

func (p *Parser) handleClassInfo(msg *msg.CDemoClassInfo) {
	if p.aborted() {
		return
	}

	err := p.stParser.OnDemoClassInfo(msg)
	if err != nil {
		panic(err)
	}

	debugAllServerClasses(p.ServerClasses())

	p.entityBinder.bindEntities()

	p.eventDispatcher.Dispatch(events.DataTablesParsed{})
}

var netMsgCreators = map[msg.NET_Messages]func() proto.Message{
	msg.NET_Messages_net_NOP:                        func() proto.Message { return &msg.CNETMsg_NOP{} },
	msg.NET_Messages_net_SplitScreenUser:            func() proto.Message { return &msg.CNETMsg_SplitScreenUser{} },
	msg.NET_Messages_net_Tick:                       func() proto.Message { return &msg.CNETMsg_Tick{} },
	msg.NET_Messages_net_StringCmd:                  func() proto.Message { return &msg.CNETMsg_StringCmd{} },
	msg.NET_Messages_net_SetConVar:                  func() proto.Message { return &msg.CNETMsg_SetConVar{} },
	msg.NET_Messages_net_SignonState:                func() proto.Message { return &msg.CNETMsg_SignonState{} },
	msg.NET_Messages_net_SpawnGroup_Load:            func() proto.Message { return &msg.CNETMsg_SpawnGroup_Load{} },
	msg.NET_Messages_net_SpawnGroup_ManifestUpdate:  func() proto.Message { return &msg.CNETMsg_SpawnGroup_ManifestUpdate{} },
	msg.NET_Messages_net_SpawnGroup_SetCreationTick: func() proto.Message { return &msg.CNETMsg_SpawnGroup_SetCreationTick{} },
	msg.NET_Messages_net_SpawnGroup_Unload:          func() proto.Message { return &msg.CNETMsg_SpawnGroup_Unload{} },
	msg.NET_Messages_net_SpawnGroup_LoadCompleted:   func() proto.Message { return &msg.CNETMsg_SpawnGroup_LoadCompleted{} },
	msg.NET_Messages_net_DebugOverlay:               func() proto.Message { return &msg.CNETMsg_DebugOverlay{} },
}

var svcMsgCreators = map[msg.SVC_Messages]func() proto.Message{
	msg.SVC_Messages_svc_ServerInfo:              func() proto.Message { return &msg.CSVCMsg_ServerInfo{} },
	msg.SVC_Messages_svc_FlattenedSerializer:     func() proto.Message { return &msg.CSVCMsg_FlattenedSerializer{} },
	msg.SVC_Messages_svc_ClassInfo:               func() proto.Message { return &msg.CSVCMsg_ClassInfo{} },
	msg.SVC_Messages_svc_SetPause:                func() proto.Message { return &msg.CSVCMsg_SetPause{} },
	msg.SVC_Messages_svc_CreateStringTable:       func() proto.Message { return &msg.CSVCMsg_CreateStringTable{} },
	msg.SVC_Messages_svc_UpdateStringTable:       func() proto.Message { return &msg.CSVCMsg_UpdateStringTable{} },
	msg.SVC_Messages_svc_VoiceInit:               func() proto.Message { return &msg.CSVCMsg_VoiceInit{} },
	msg.SVC_Messages_svc_VoiceData:               func() proto.Message { return &msg.CSVCMsg_VoiceData{} },
	msg.SVC_Messages_svc_Print:                   func() proto.Message { return &msg.CSVCMsg_Print{} },
	msg.SVC_Messages_svc_Sounds:                  func() proto.Message { return &msg.CSVCMsg_Sounds{} },
	msg.SVC_Messages_svc_SetView:                 func() proto.Message { return &msg.CSVCMsg_SetView{} },
	msg.SVC_Messages_svc_ClearAllStringTables:    func() proto.Message { return &msg.CSVCMsg_ClearAllStringTables{} },
	msg.SVC_Messages_svc_CmdKeyValues:            func() proto.Message { return &msg.CSVCMsg_CmdKeyValues{} },
	msg.SVC_Messages_svc_BSPDecal:                func() proto.Message { return &msg.CSVCMsg_BSPDecal{} },
	msg.SVC_Messages_svc_SplitScreen:             func() proto.Message { return &msg.CSVCMsg_SplitScreen{} },
	msg.SVC_Messages_svc_PacketEntities:          func() proto.Message { return &msg.CSVCMsg_PacketEntities{} },
	msg.SVC_Messages_svc_Prefetch:                func() proto.Message { return &msg.CSVCMsg_Prefetch{} },
	msg.SVC_Messages_svc_Menu:                    func() proto.Message { return &msg.CSVCMsg_Menu{} },
	msg.SVC_Messages_svc_GetCvarValue:            func() proto.Message { return &msg.CSVCMsg_GetCvarValue{} },
	msg.SVC_Messages_svc_StopSound:               func() proto.Message { return &msg.CSVCMsg_StopSound{} },
	msg.SVC_Messages_svc_PeerList:                func() proto.Message { return &msg.CSVCMsg_PeerList{} },
	msg.SVC_Messages_svc_PacketReliable:          func() proto.Message { return &msg.CSVCMsg_PacketReliable{} },
	msg.SVC_Messages_svc_HLTVStatus:              func() proto.Message { return &msg.CSVCMsg_HLTVStatus{} },
	msg.SVC_Messages_svc_ServerSteamID:           func() proto.Message { return &msg.CSVCMsg_ServerSteamID{} },
	msg.SVC_Messages_svc_FullFrameSplit:          func() proto.Message { return &msg.CSVCMsg_FullFrameSplit{} },
	msg.SVC_Messages_svc_RconServerDetails:       func() proto.Message { return &msg.CSVCMsg_RconServerDetails{} },
	msg.SVC_Messages_svc_UserMessage:             func() proto.Message { return &msg.CSVCMsg_UserMessage{} },
	msg.SVC_Messages_svc_Broadcast_Command:       func() proto.Message { return &msg.CSVCMsg_Broadcast_Command{} },
	msg.SVC_Messages_svc_HltvFixupOperatorStatus: func() proto.Message { return &msg.CSVCMsg_HltvFixupOperatorStatus{} },
	msg.SVC_Messages_svc_UserCmds:                func() proto.Message { return &msg.CSVCMsg_UserCommands{} },
	msg.SVC_Messages_svc_NextMsgPredicted:        func() proto.Message { return &msg.CSVCMsg_NextMsgPredicted{} },
	msg.SVC_Messages_svc_EncryptedData:           func() proto.Message { return &msg.CSVCMsg_EncryptedData{} },
}

var usrMsgCreators = map[msg.EBaseUserMessages]func() proto.Message{
	msg.EBaseUserMessages_UM_AchievementEvent:        func() proto.Message { return &msg.CUserMessageAchievementEvent{} },
	msg.EBaseUserMessages_UM_CurrentTimescale:        func() proto.Message { return &msg.CUserMessageCurrentTimescale{} },
	msg.EBaseUserMessages_UM_DesiredTimescale:        func() proto.Message { return &msg.CUserMessageDesiredTimescale{} },
	msg.EBaseUserMessages_UM_Fade:                    func() proto.Message { return &msg.CUserMessageFade{} },
	msg.EBaseUserMessages_UM_GameTitle:               func() proto.Message { return &msg.CUserMessageGameTitle{} },
	msg.EBaseUserMessages_UM_HudMsg:                  func() proto.Message { return &msg.CUserMessageHudMsg{} },
	msg.EBaseUserMessages_UM_HudText:                 func() proto.Message { return &msg.CUserMessageHudText{} },
	msg.EBaseUserMessages_UM_ColoredText:             func() proto.Message { return &msg.CUserMessageColoredText{} },
	msg.EBaseUserMessages_UM_RequestState:            func() proto.Message { return &msg.CUserMessageRequestState{} },
	msg.EBaseUserMessages_UM_ResetHUD:                func() proto.Message { return &msg.CUserMessageResetHUD{} },
	msg.EBaseUserMessages_UM_Rumble:                  func() proto.Message { return &msg.CUserMessageRumble{} },
	msg.EBaseUserMessages_UM_SayText:                 func() proto.Message { return &msg.CUserMessageSayText{} },
	msg.EBaseUserMessages_UM_SayText2:                func() proto.Message { return &msg.CUserMessageSayText2{} },
	msg.EBaseUserMessages_UM_SayTextChannel:          func() proto.Message { return &msg.CUserMessageSayTextChannel{} },
	msg.EBaseUserMessages_UM_Shake:                   func() proto.Message { return &msg.CUserMessageShake{} },
	msg.EBaseUserMessages_UM_ShakeDir:                func() proto.Message { return &msg.CUserMessageShakeDir{} },
	msg.EBaseUserMessages_UM_TextMsg:                 func() proto.Message { return &msg.CUserMessageTextMsg{} },
	msg.EBaseUserMessages_UM_ScreenTilt:              func() proto.Message { return &msg.CUserMessageScreenTilt{} },
	msg.EBaseUserMessages_UM_VoiceMask:               func() proto.Message { return &msg.CUserMessageVoiceMask{} },
	msg.EBaseUserMessages_UM_SendAudio:               func() proto.Message { return &msg.CUserMessageSendAudio{} },
	msg.EBaseUserMessages_UM_ItemPickup:              func() proto.Message { return &msg.CUserMessageItemPickup{} },
	msg.EBaseUserMessages_UM_AmmoDenied:              func() proto.Message { return &msg.CUserMessageAmmoDenied{} },
	msg.EBaseUserMessages_UM_ShowMenu:                func() proto.Message { return &msg.CUserMessageShowMenu{} },
	msg.EBaseUserMessages_UM_CreditsMsg:              func() proto.Message { return &msg.CUserMessageCreditsMsg{} },
	msg.EBaseUserMessages_UM_CloseCaptionPlaceholder: func() proto.Message { return &msg.CUserMessageCloseCaptionPlaceholder{} },
	msg.EBaseUserMessages_UM_CameraTransition:        func() proto.Message { return &msg.CUserMessageCameraTransition{} },
	msg.EBaseUserMessages_UM_AudioParameter:          func() proto.Message { return &msg.CUserMessageAudioParameter{} },
	msg.EBaseUserMessages_UM_ParticleManager:         func() proto.Message { return &msg.CUserMsg_ParticleManager{} },
	msg.EBaseUserMessages_UM_HudError:                func() proto.Message { return &msg.CUserMsg_HudError{} },
	msg.EBaseUserMessages_UM_CustomGameEvent:         func() proto.Message { return &msg.CUserMsg_CustomGameEvent{} },
	msg.EBaseUserMessages_UM_AnimGraphUpdate:         func() proto.Message { return &msg.CUserMessageAnimStateGraphState{} },
	msg.EBaseUserMessages_UM_HapticsManagerPulse:     func() proto.Message { return &msg.CUserMessageHapticsManagerPulse{} },
	msg.EBaseUserMessages_UM_HapticsManagerEffect:    func() proto.Message { return &msg.CUserMessageHapticsManagerEffect{} },
	msg.EBaseUserMessages_UM_UpdateCssClasses:        func() proto.Message { return &msg.CUserMessageUpdateCssClasses{} },
	msg.EBaseUserMessages_UM_ServerFrameTime:         func() proto.Message { return &msg.CUserMessageServerFrameTime{} },
	msg.EBaseUserMessages_UM_LagCompensationError:    func() proto.Message { return &msg.CUserMessageLagCompensationError{} },
	msg.EBaseUserMessages_UM_RequestDllStatus:        func() proto.Message { return &msg.CUserMessageRequestDllStatus{} },
	msg.EBaseUserMessages_UM_RequestUtilAction:       func() proto.Message { return &msg.CUserMessageRequestUtilAction{} },
	msg.EBaseUserMessages_UM_RequestInventory:        func() proto.Message { return &msg.CUserMessageRequestInventory{} },
	msg.EBaseUserMessages_UM_InventoryResponse:       func() proto.Message { return &msg.CUserMessage_Inventory_Response{} },
	msg.EBaseUserMessages_UM_UtilActionResponse:      func() proto.Message { return &msg.CUserMessage_UtilMsg_Response{} },
	msg.EBaseUserMessages_UM_DllStatusResponse:       func() proto.Message { return &msg.CUserMessage_DllStatus{} },
	msg.EBaseUserMessages_UM_RequestDiagnostic:       func() proto.Message { return &msg.CUserMessageRequestDiagnostic{} },
	msg.EBaseUserMessages_UM_DiagnosticResponse:      func() proto.Message { return &msg.CUserMessage_Diagnostic_Response{} },
	msg.EBaseUserMessages_UM_ExtraUserData:           func() proto.Message { return &msg.CUserMessage_ExtraUserData{} },
	msg.EBaseUserMessages_UM_NotifyResponseFound:     func() proto.Message { return &msg.CUserMessage_NotifyResponseFound{} },
	msg.EBaseUserMessages_UM_PlayResponseConditional: func() proto.Message { return &msg.CUserMessage_PlayResponseConditional{} },
	msg.EBaseUserMessages_UM_UserSentBugBug:          func() proto.Message { return &msg.CUserMessage_UserSentBugBug{} },
	msg.EBaseUserMessages_UM_UsageReport:             func() proto.Message { return &msg.CUserMessage_UsageReport{} },
}

var emCreators = map[msg.EBaseEntityMessages]func() proto.Message{
	msg.EBaseEntityMessages_EM_PlayJingle:     func() proto.Message { return &msg.CEntityMessagePlayJingle{} },
	msg.EBaseEntityMessages_EM_ScreenOverlay:  func() proto.Message { return &msg.CEntityMessageScreenOverlay{} },
	msg.EBaseEntityMessages_EM_PropagateForce: func() proto.Message { return &msg.CEntityMessagePropagateForce{} },
	msg.EBaseEntityMessages_EM_DoSpark:        func() proto.Message { return &msg.CEntityMessageDoSpark{} },
	msg.EBaseEntityMessages_EM_FixAngle:       func() proto.Message { return &msg.CEntityMessageFixAngle{} },
}

var gameEventCreators = map[msg.EBaseGameEvents]func() proto.Message{
	msg.EBaseGameEvents_GE_VDebugGameSessionIDEvent:   func() proto.Message { return &msg.CMsgVDebugGameSessionIDEvent{} },
	msg.EBaseGameEvents_GE_PlaceDecalEvent:            func() proto.Message { return &msg.CMsgPlaceDecalEvent{} },
	msg.EBaseGameEvents_GE_ClearWorldDecalsEvent:      func() proto.Message { return &msg.CMsgClearWorldDecalsEvent{} },
	msg.EBaseGameEvents_GE_ClearEntityDecalsEvent:     func() proto.Message { return &msg.CMsgClearEntityDecalsEvent{} },
	msg.EBaseGameEvents_GE_ClearDecalsForEntityEvent:  func() proto.Message { return &msg.CMsgClearDecalsForEntityEvent{} },
	msg.EBaseGameEvents_GE_Source1LegacyGameEventList: func() proto.Message { return &msg.CMsgSource1LegacyGameEventList{} },
	msg.EBaseGameEvents_GE_Source1LegacyListenEvents:  func() proto.Message { return &msg.CMsgSource1LegacyListenEvents{} },
	msg.EBaseGameEvents_GE_Source1LegacyGameEvent:     func() proto.Message { return &msg.CMsgSource1LegacyGameEvent{} },
	msg.EBaseGameEvents_GE_SosStartSoundEvent:         func() proto.Message { return &msg.CMsgSosStartSoundEvent{} },
	msg.EBaseGameEvents_GE_SosStopSoundEvent:          func() proto.Message { return &msg.CMsgSosStopSoundEvent{} },
	msg.EBaseGameEvents_GE_SosSetSoundEventParams:     func() proto.Message { return &msg.CMsgSosSetSoundEventParams{} },
	msg.EBaseGameEvents_GE_SosSetLibraryStackFields:   func() proto.Message { return &msg.CMsgSosSetLibraryStackFields{} },
	msg.EBaseGameEvents_GE_SosStopSoundEventHash:      func() proto.Message { return &msg.CMsgSosStopSoundEventHash{} },
	msg.EBaseGameEvents_GE_ClothStiffenAnimEvent:      func() proto.Message { return &msg.CMsgClothStiffenAnimEvent{} },
	msg.EBaseGameEvents_GE_ClothEffectAnimEvent:       func() proto.Message { return &msg.CMsgClothEffectAnimEvent{} },
}

var csgoGameEventCreators = map[msg.ECsgoGameEvents]func() proto.Message{
	msg.ECsgoGameEvents_GE_PlayerAnimEventId: func() proto.Message { return &msg.CMsgTEPlayerAnimEvent{} },
	msg.ECsgoGameEvents_GE_RadioIconEventId:  func() proto.Message { return &msg.CMsgTERadioIcon{} },
	msg.ECsgoGameEvents_GE_FireBulletsId:     func() proto.Message { return &msg.CMsgTEFireBullets{} },
	msg.ECsgoGameEvents_GE_PlayerBulletHitId: func() proto.Message { return &msg.CMsgPlayerBulletHit{} },
}

var csUsrMsgCreators = map[msg.ECstrike15UserMessages]func() proto.Message{
	msg.ECstrike15UserMessages_CS_UM_VGUIMenu:                     func() proto.Message { return &msg.CCSUsrMsg_VGUIMenu{} },
	msg.ECstrike15UserMessages_CS_UM_Geiger:                       func() proto.Message { return &msg.CCSUsrMsg_Geiger{} },
	msg.ECstrike15UserMessages_CS_UM_Train:                        func() proto.Message { return &msg.CCSUsrMsg_Train{} },
	msg.ECstrike15UserMessages_CS_UM_HudText:                      func() proto.Message { return &msg.CCSUsrMsg_HudText{} },
	msg.ECstrike15UserMessages_CS_UM_HudMsg:                       func() proto.Message { return &msg.CCSUsrMsg_HudMsg{} },
	msg.ECstrike15UserMessages_CS_UM_ResetHud:                     func() proto.Message { return &msg.CCSUsrMsg_ResetHud{} },
	msg.ECstrike15UserMessages_CS_UM_GameTitle:                    func() proto.Message { return &msg.CCSUsrMsg_GameTitle{} },
	msg.ECstrike15UserMessages_CS_UM_Shake:                        func() proto.Message { return &msg.CCSUsrMsg_Shake{} },
	msg.ECstrike15UserMessages_CS_UM_Fade:                         func() proto.Message { return &msg.CCSUsrMsg_Fade{} },
	msg.ECstrike15UserMessages_CS_UM_Rumble:                       func() proto.Message { return &msg.CCSUsrMsg_Rumble{} },
	msg.ECstrike15UserMessages_CS_UM_CloseCaption:                 func() proto.Message { return &msg.CCSUsrMsg_CloseCaption{} },
	msg.ECstrike15UserMessages_CS_UM_CloseCaptionDirect:           func() proto.Message { return &msg.CCSUsrMsg_CloseCaptionDirect{} },
	msg.ECstrike15UserMessages_CS_UM_SendAudio:                    func() proto.Message { return &msg.CCSUsrMsg_SendAudio{} },
	msg.ECstrike15UserMessages_CS_UM_RawAudio:                     func() proto.Message { return &msg.CCSUsrMsg_RawAudio{} },
	msg.ECstrike15UserMessages_CS_UM_VoiceMask:                    func() proto.Message { return &msg.CCSUsrMsg_VoiceMask{} },
	msg.ECstrike15UserMessages_CS_UM_RequestState:                 func() proto.Message { return &msg.CCSUsrMsg_RequestState{} },
	msg.ECstrike15UserMessages_CS_UM_Damage:                       func() proto.Message { return &msg.CCSUsrMsg_Damage{} },
	msg.ECstrike15UserMessages_CS_UM_RadioText:                    func() proto.Message { return &msg.CCSUsrMsg_RadioText{} },
	msg.ECstrike15UserMessages_CS_UM_HintText:                     func() proto.Message { return &msg.CCSUsrMsg_HintText{} },
	msg.ECstrike15UserMessages_CS_UM_KeyHintText:                  func() proto.Message { return &msg.CCSUsrMsg_KeyHintText{} },
	msg.ECstrike15UserMessages_CS_UM_ProcessSpottedEntityUpdate:   func() proto.Message { return &msg.CCSUsrMsg_ProcessSpottedEntityUpdate{} },
	msg.ECstrike15UserMessages_CS_UM_ReloadEffect:                 func() proto.Message { return &msg.CCSUsrMsg_ReloadEffect{} },
	msg.ECstrike15UserMessages_CS_UM_AdjustMoney:                  func() proto.Message { return &msg.CCSUsrMsg_AdjustMoney{} },
	msg.ECstrike15UserMessages_CS_UM_StopSpectatorMode:            func() proto.Message { return &msg.CCSUsrMsg_StopSpectatorMode{} },
	msg.ECstrike15UserMessages_CS_UM_KillCam:                      func() proto.Message { return &msg.CCSUsrMsg_KillCam{} },
	msg.ECstrike15UserMessages_CS_UM_DesiredTimescale:             func() proto.Message { return &msg.CCSUsrMsg_DesiredTimescale{} },
	msg.ECstrike15UserMessages_CS_UM_CurrentTimescale:             func() proto.Message { return &msg.CCSUsrMsg_CurrentTimescale{} },
	msg.ECstrike15UserMessages_CS_UM_AchievementEvent:             func() proto.Message { return &msg.CCSUsrMsg_AchievementEvent{} },
	msg.ECstrike15UserMessages_CS_UM_MatchEndConditions:           func() proto.Message { return &msg.CCSUsrMsg_MatchEndConditions{} },
	msg.ECstrike15UserMessages_CS_UM_DisconnectToLobby:            func() proto.Message { return &msg.CCSUsrMsg_DisconnectToLobby{} },
	msg.ECstrike15UserMessages_CS_UM_PlayerStatsUpdate:            func() proto.Message { return &msg.CCSUsrMsg_PlayerStatsUpdate{} },
	msg.ECstrike15UserMessages_CS_UM_ClientInfo:                   func() proto.Message { return &msg.CCSUsrMsg_ClientInfo{} },
	msg.ECstrike15UserMessages_CS_UM_XRankGet:                     func() proto.Message { return &msg.CCSUsrMsg_XRankGet{} },
	msg.ECstrike15UserMessages_CS_UM_XRankUpd:                     func() proto.Message { return &msg.CCSUsrMsg_XRankUpd{} },
	msg.ECstrike15UserMessages_CS_UM_CallVoteFailed:               func() proto.Message { return &msg.CCSUsrMsg_CallVoteFailed{} },
	msg.ECstrike15UserMessages_CS_UM_VoteStart:                    func() proto.Message { return &msg.CCSUsrMsg_VoteStart{} },
	msg.ECstrike15UserMessages_CS_UM_VotePass:                     func() proto.Message { return &msg.CCSUsrMsg_VotePass{} },
	msg.ECstrike15UserMessages_CS_UM_VoteFailed:                   func() proto.Message { return &msg.CCSUsrMsg_VoteFailed{} },
	msg.ECstrike15UserMessages_CS_UM_VoteSetup:                    func() proto.Message { return &msg.CCSUsrMsg_VoteSetup{} },
	msg.ECstrike15UserMessages_CS_UM_ServerRankRevealAll:          func() proto.Message { return &msg.CCSUsrMsg_ServerRankRevealAll{} },
	msg.ECstrike15UserMessages_CS_UM_SendLastKillerDamageToClient: func() proto.Message { return &msg.CCSUsrMsg_SendLastKillerDamageToClient{} },
	msg.ECstrike15UserMessages_CS_UM_ServerRankUpdate:             func() proto.Message { return &msg.CCSUsrMsg_ServerRankUpdate{} },
	msg.ECstrike15UserMessages_CS_UM_ItemPickup:                   func() proto.Message { return &msg.CCSUsrMsg_ItemPickup{} },
	msg.ECstrike15UserMessages_CS_UM_ShowMenu:                     func() proto.Message { return &msg.CCSUsrMsg_ShowMenu{} },
	msg.ECstrike15UserMessages_CS_UM_BarTime:                      func() proto.Message { return &msg.CCSUsrMsg_BarTime{} },
	msg.ECstrike15UserMessages_CS_UM_AmmoDenied:                   func() proto.Message { return &msg.CCSUsrMsg_AmmoDenied{} },
	msg.ECstrike15UserMessages_CS_UM_MarkAchievement:              func() proto.Message { return &msg.CCSUsrMsg_MarkAchievement{} },
	msg.ECstrike15UserMessages_CS_UM_MatchStatsUpdate:             func() proto.Message { return &msg.CCSUsrMsg_MatchStatsUpdate{} },
	msg.ECstrike15UserMessages_CS_UM_ItemDrop:                     func() proto.Message { return &msg.CCSUsrMsg_ItemDrop{} },
	msg.ECstrike15UserMessages_CS_UM_SendPlayerItemDrops:          func() proto.Message { return &msg.CCSUsrMsg_SendPlayerItemDrops{} },
	msg.ECstrike15UserMessages_CS_UM_RoundBackupFilenames:         func() proto.Message { return &msg.CCSUsrMsg_RoundBackupFilenames{} },
	msg.ECstrike15UserMessages_CS_UM_SendPlayerItemFound:          func() proto.Message { return &msg.CCSUsrMsg_SendPlayerItemFound{} },
	msg.ECstrike15UserMessages_CS_UM_ReportHit:                    func() proto.Message { return &msg.CCSUsrMsg_ReportHit{} },
	msg.ECstrike15UserMessages_CS_UM_XpUpdate:                     func() proto.Message { return &msg.CCSUsrMsg_XpUpdate{} },
	msg.ECstrike15UserMessages_CS_UM_QuestProgress:                func() proto.Message { return &msg.CCSUsrMsg_QuestProgress{} },
	msg.ECstrike15UserMessages_CS_UM_ScoreLeaderboardData:         func() proto.Message { return &msg.CCSUsrMsg_ScoreLeaderboardData{} },
	msg.ECstrike15UserMessages_CS_UM_PlayerDecalDigitalSignature:  func() proto.Message { return &msg.CCSUsrMsg_PlayerDecalDigitalSignature{} },
	msg.ECstrike15UserMessages_CS_UM_WeaponSound:                  func() proto.Message { return &msg.CCSUsrMsg_WeaponSound{} },
	msg.ECstrike15UserMessages_CS_UM_UpdateScreenHealthBar:        func() proto.Message { return &msg.CCSUsrMsg_UpdateScreenHealthBar{} },
	msg.ECstrike15UserMessages_CS_UM_EntityOutlineHighlight:       func() proto.Message { return &msg.CCSUsrMsg_EntityOutlineHighlight{} },
	msg.ECstrike15UserMessages_CS_UM_SSUI:                         func() proto.Message { return &msg.CCSUsrMsg_SSUI{} },
	msg.ECstrike15UserMessages_CS_UM_SurvivalStats:                func() proto.Message { return &msg.CCSUsrMsg_SurvivalStats{} },
	msg.ECstrike15UserMessages_CS_UM_DisconnectToLobby2:           func() proto.Message { return &msg.CCSUsrMsg_DisconnectToLobby{} },
	msg.ECstrike15UserMessages_CS_UM_EndOfMatchAllPlayersData:     func() proto.Message { return &msg.CCSUsrMsg_EndOfMatchAllPlayersData{} },
	msg.ECstrike15UserMessages_CS_UM_PostRoundDamageReport:        func() proto.Message { return &msg.CCSUsrMsg_PostRoundDamageReport{} },
	msg.ECstrike15UserMessages_CS_UM_RoundEndReportData:           func() proto.Message { return &msg.CCSUsrMsg_RoundEndReportData{} },
	msg.ECstrike15UserMessages_CS_UM_CurrentRoundOdds:             func() proto.Message { return &msg.CCSUsrMsg_CurrentRoundOdds{} },
	msg.ECstrike15UserMessages_CS_UM_DeepStats:                    func() proto.Message { return &msg.CCSUsrMsg_DeepStats{} },
	msg.ECstrike15UserMessages_CS_UM_ShootInfo:                    func() proto.Message { return &msg.CCSUsrMsg_ShootInfo{} },
	msg.ECstrike15UserMessages_CS_UM_CounterStrafe:                func() proto.Message { return &msg.CCSUsrMsg_CounterStrafe{} },
	msg.ECstrike15UserMessages_CS_UM_DamagePrediction:             func() proto.Message { return &msg.CCSUsrMsg_DamagePrediction{} },
	msg.ECstrike15UserMessages_CS_UM_RecurringMissionSchema:       func() proto.Message { return &msg.CCSUsrMsg_RecurringMissionSchema{} },
	msg.ECstrike15UserMessages_CS_UM_SendPlayerLoadout:            func() proto.Message { return &msg.CCSUsrMsg_SendPlayerLoadout{} },
	msg.ECstrike15UserMessages_CS_UM_WeaponMagDrop:                func() proto.Message { return &msg.CCSUsrMsg_WeaponMagDrop{} },
}

var teCreators = map[msg.ETEProtobufIds]func() proto.Message{
	msg.ETEProtobufIds_TE_EffectDispatchId: func() proto.Message { return &msg.CMsgTEEffectDispatch{} },
	msg.ETEProtobufIds_TE_ArmorRicochetId:  func() proto.Message { return &msg.CMsgTEArmorRicochet{} },
	msg.ETEProtobufIds_TE_BeamEntPointId:   func() proto.Message { return &msg.CMsgTEBeamEntPoint{} },
	msg.ETEProtobufIds_TE_BeamEntsId:       func() proto.Message { return &msg.CMsgTEBeamEnts{} },
	msg.ETEProtobufIds_TE_BeamPointsId:     func() proto.Message { return &msg.CMsgTEBeamPoints{} },
	msg.ETEProtobufIds_TE_BeamRingId:       func() proto.Message { return &msg.CMsgTEBeamRing{} },
	msg.ETEProtobufIds_TE_BubblesId:        func() proto.Message { return &msg.CMsgTEBubbles{} },
	msg.ETEProtobufIds_TE_BubbleTrailId:    func() proto.Message { return &msg.CMsgTEBubbleTrail{} },
	msg.ETEProtobufIds_TE_DecalId:          func() proto.Message { return &msg.CMsgTEDecal{} },
	msg.ETEProtobufIds_TE_WorldDecalId:     func() proto.Message { return &msg.CMsgTEWorldDecal{} },
	msg.ETEProtobufIds_TE_EnergySplashId:   func() proto.Message { return &msg.CMsgTEEnergySplash{} },
	msg.ETEProtobufIds_TE_FizzId:           func() proto.Message { return &msg.CMsgTEFizz{} },
	msg.ETEProtobufIds_TE_ShatterSurfaceId: func() proto.Message { return &msg.CMsgTEShatterSurface{} },
	msg.ETEProtobufIds_TE_GlowSpriteId:     func() proto.Message { return &msg.CMsgTEGlowSprite{} },
	msg.ETEProtobufIds_TE_ImpactId:         func() proto.Message { return &msg.CMsgTEImpact{} },
	msg.ETEProtobufIds_TE_MuzzleFlashId:    func() proto.Message { return &msg.CMsgTEMuzzleFlash{} },
	msg.ETEProtobufIds_TE_BloodStreamId:    func() proto.Message { return &msg.CMsgTEBloodStream{} },
	msg.ETEProtobufIds_TE_ExplosionId:      func() proto.Message { return &msg.CMsgTEExplosion{} },
	msg.ETEProtobufIds_TE_DustId:           func() proto.Message { return &msg.CMsgTEDust{} },
	msg.ETEProtobufIds_TE_LargeFunnelId:    func() proto.Message { return &msg.CMsgTELargeFunnel{} },
	msg.ETEProtobufIds_TE_SparksId:         func() proto.Message { return &msg.CMsgTESparks{} },
	msg.ETEProtobufIds_TE_PhysicsPropId:    func() proto.Message { return &msg.CMsgTEPhysicsProp{} },
	msg.ETEProtobufIds_TE_SmokeId:          func() proto.Message { return &msg.CMsgTESmoke{} },
}

var bidirectionalMessageCreators = map[msg.Bidirectional_Messages]func() proto.Message{
	msg.Bidirectional_Messages_bi_RebroadcastGameEvent: func() proto.Message { return &msg.CBidirMsg_RebroadcastGameEvent{} },
	msg.Bidirectional_Messages_bi_RebroadcastSource:    func() proto.Message { return &msg.CBidirMsg_RebroadcastSource{} },
	msg.Bidirectional_Messages_bi_GameEvent_DEPRECATED: func() proto.Message { return &msg.CBidirMsg_RebroadcastGameEvent{} },
	msg.Bidirectional_Messages_bi_PredictionEvent:      func() proto.Message { return &msg.CBidirMsg_PredictionEvent{} },
}

type pendingMessage struct {
	t        int32
	priority int // see messagePriority()
	buf      []byte
}

// Priorities of net-messages: the messages of a packet are queued in this order, see queueNetMessages().
const (
	priorityContext = iota
	priorityDefault
	priorityEntities
	numPriorities
)

// messagePriority returns the priority of messages of type t.
func messagePriority(t int32) int {
	switch t {
	case
		// These messages provide context needed for the rest of the tick
		// and should have the highest priority.
		int32(msg.NET_Messages_net_Tick),
		int32(msg.SVC_Messages_svc_CreateStringTable),
		int32(msg.SVC_Messages_svc_UpdateStringTable),
		int32(msg.NET_Messages_net_SpawnGroup_Load):
		return priorityContext

	case
		// These messages benefit from having context but may also need to
		// provide context in terms of delta updates.
		int32(msg.SVC_Messages_svc_PacketEntities):
		return priorityEntities
	}

	return priorityDefault
}

// msgCreatorForType returns the creator for a net-message type, or nil if the type is unknown.
func msgCreatorForType(t int32) func() proto.Message {
	switch {
	case t < int32(msg.SVC_Messages_svc_ServerInfo):
		msgCreator := netMsgCreators[msg.NET_Messages(t)]
		if msgCreator == nil {
			msgCreator = bidirectionalMessageCreators[msg.Bidirectional_Messages(t)]
		}

		return msgCreator
	case t < int32(msg.EBaseUserMessages_UM_AchievementEvent):
		return svcMsgCreators[msg.SVC_Messages(t)]
	case t < int32(msg.EBaseGameEvents_GE_VDebugGameSessionIDEvent):
		msgCreator := usrMsgCreators[msg.EBaseUserMessages(t)]
		if msgCreator == nil {
			msgCreator = emCreators[msg.EBaseEntityMessages(t)]
		}

		return msgCreator
	case t < int32(msg.ECstrike15UserMessages_CS_UM_VGUIMenu):
		return gameEventCreators[msg.EBaseGameEvents(t)]
	case t < int32(msg.ETEProtobufIds_TE_EffectDispatchId):
		return csUsrMsgCreators[msg.ECstrike15UserMessages(t)]
	case t < int32(msg.ECsgoGameEvents_GE_PlayerAnimEventId):
		return teCreators[msg.ETEProtobufIds(t)]
	default:
		return csgoGameEventCreators[msg.ECsgoGameEvents(t)]
	}
}

// remainingBits returns the number of bits r has left to read of a buffer with totalBits bits.
// It's 0 if r read past the end already.
func remainingBits(r *bitread.BitReader, totalBits uint64) uint64 {
	pos := uint64(r.ActualPosition())
	if pos > totalBits {
		return 0
	}

	return totalBits - pos
}

// queueDemoPacket queues a DEM_Packet (or DEM_SignonPacket) with its net-messages, see queueNetMessages().
func (p *Parser) queueDemoPacket(tick ingameTickNumber, payload []byte, compressed, isCSTVBroadcast bool) error {
	b := p.queue.begin()
	defer p.queue.publish()
	defer b.dropFrame() // in case of an error

	var encoded []byte

	if compressed {
		n, err := decodedSnappyLen(payload, maxFramePayload)
		if err != nil {
			return err
		}

		encoded, err = decodeSnappy(b.alloc(n), payload, maxFramePayload)
		if err != nil {
			return err
		}
	} else {
		encoded = b.alloc(len(payload))
		copy(encoded, payload)
	}

	if isCSTVBroadcast {
		b.msgs = append(b.msgs, queuedMsg{typ: cstvPacketType, encoded: encoded})

		return p.queueNetMessages(b, tick, encoded, false)
	}

	data, err := demoPacketData(encoded)
	if err != nil {
		return err
	}

	b.msgs = append(b.msgs, queuedMsg{typ: packetType, encoded: encoded})

	return p.queueNetMessages(b, tick, data, false)
}

// queueFullPacket queues a DEM_FullPacket with its string tables and net-messages, see queueNetMessages().
func (p *Parser) queueFullPacket(tick ingameTickNumber, m *msg.CDemoFullPacket) error {
	b := p.queue.begin()
	defer p.queue.publish()
	defer b.dropFrame() // in case of an error

	b.msgs = append(b.msgs, queuedMsg{msg: m}, queuedMsg{msg: m.StringTable})

	return p.queueNetMessages(b, tick, m.GetPacket().GetData(), true)
}

// queueNetMessages adds the net-messages of a packet's data to b and ends the frame.
// It's called on the parsing goroutine.
//
// If it returns an error, the frame can't be decoded completely and has to be skipped as a whole, see frameBatch.dropFrame().
func (p *Parser) queueNetMessages(b *frameBatch, tick ingameTickNumber, data []byte, isFullPacket bool) error {
	p.pendingMessagesCache = p.pendingMessagesCache[:0]

	for r := (netMsgReader{data: data}); r.more(); {
		t, size, err := r.readHeader()
		if err != nil {
			return err
		}

		if t == int32(msg.SVC_Messages_svc_UserCmds) && p.config.UserCmdParsing == UserCmdParsingDisabled {
			// The parser doesn't use them, and there are about 10 per tick: skip them without copying or decoding.
			r.skip(size)

			continue
		}

		buf := b.alloc(int(size))
		r.read(buf)

		p.pendingMessagesCache = append(p.pendingMessagesCache, pendingMessage{t: t, priority: messagePriority(t), buf: buf})
	}

	// A pass per priority is faster than sorting the few messages.
	for priority := range numPriorities {
		for _, m := range p.pendingMessagesCache {
			if m.priority != priority {
				continue
			}

			err := p.queueNetMessage(b, m, isFullPacket)
			if err != nil {
				return fmt.Errorf("failed to unmarshal net-message of type %d: %w", m.t, err)
			}
		}
	}

	p.endFrame(b, tick, true)

	return nil
}

// queueNetMessage adds m to b. It's only decoded if it has a handler, see handleMsg(), otherwise it's only checked.
func (p *Parser) queueNetMessage(b *frameBatch, m pendingMessage, isFullPacket bool) error {
	if m.t == int32(msg.SVC_Messages_svc_UserCmds) {
		if isFullPacket {
			p.queueFullPacketUserCommands(b, m.buf)

			return nil
		}

		if p.queueUserCmdButtons(b, m.buf) {
			return nil
		}
	}

	typ := p.netMsgType(m.t)

	if typ == nil {
		// Queued in order with the net-messages, so it's only dispatched if the packet can be decoded completely.
		b.msgs = append(b.msgs, queuedMsg{msg: queuedParserWarn{
			Message: fmt.Sprintf("unknown message type: %d", m.t),
			Type:    events.WarnTypeUnknownProtobufMessage,
		}})

		return nil
	}

	switch {
	case typ.goType == packetEntitiesType:
		if p.msgDispatcher.HasUserHandlersOf(typ.goType) {
			break
		}

		if entities := b.allocEntities(); entities.decode(m.buf, typ.descriptor) {
			b.msgs = append(b.msgs, queuedMsg{msg: entities, typ: typ, encoded: m.buf})

			return nil
		}

	case !p.msgDispatcher.HasHandlersOf(typ.goType) && validMessage(m.buf, typ.descriptor):
		b.msgs = append(b.msgs, queuedMsg{typ: typ, encoded: m.buf})

		return nil
	}

	decoded, err := typ.decode(m.buf)
	if err != nil {
		return err
	}

	b.msgs = append(b.msgs, queuedMsg{msg: decoded})

	return nil
}

// queueFullPacketUserCommands adds the user commands of a DEM_FullPacket to b if they're used.
//
// Full packets are seek/checkpoint snapshots. Their embedded
// usercmds are not transports delivered to the command handler;
// replaying them would duplicate the following packet stream.
// They only seed the decoder of players that have no command yet, see handleFullPacketUserCommands().
// The seed is optional: if the message can't be decoded, the live stream re-establishes the baseline.
func (p *Parser) queueFullPacketUserCommands(b *frameBatch, buf []byte) {
	if !p.config.UserCmdParsing.reconstructsUserCmds() {
		return
	}

	commands := new(msg.CSVCMsg_UserCommands)

	if proto.Unmarshal(buf, commands) == nil {
		b.msgs = append(b.msgs, queuedMsg{msg: fullPacketUserCommands{commands}})
	}
}

func (p *Parser) handleFileInfo(msg *msg.CDemoFileInfo) {
	if p.aborted() {
		return
	}

	p.header.PlaybackTicks = int(msg.GetPlaybackTicks())
	p.playbackFrames.Store(int64(msg.GetPlaybackFrames()))
	p.header.PlaybackTime = time.Duration(msg.GetPlaybackTime()) * time.Second
}

//go:embed event-list-dump/*.bin
var eventListFolder embed.FS

func getGameEventListBinForProtocol(networkProtocol int) ([]byte, error) {
	switch {
	case networkProtocol < 13992:
		return eventListFolder.ReadFile("event-list-dump/13990.bin")

	case networkProtocol < 14023:
		return eventListFolder.ReadFile("event-list-dump/13992.bin")

	case networkProtocol < 14069:
		return eventListFolder.ReadFile("event-list-dump/14023.bin")

	case networkProtocol < 14089:
		return eventListFolder.ReadFile("event-list-dump/14070.bin")

	case networkProtocol < 14113:
		return eventListFolder.ReadFile("event-list-dump/14089.bin")

	default:
		return eventListFolder.ReadFile("event-list-dump/14113.bin")
	}
}

// fullPacketUserCommands are the user commands of a DEM_FullPacket, see handleFullPacketUserCommands().
// The field isn't embedded: that would make the type a proto.Message, which OnNetMessage handlers would receive.
type fullPacketUserCommands struct {
	commands *msg.CSVCMsg_UserCommands
}

// handleFullPacketUserCommands seeds the user command decoder of each player that has no command yet
// with the player's full command from a DEM_FullPacket.
//
// Live user commands are mostly delta-encoded, and a delta can only be decoded against the player's previous command.
// Without a seed, a player's commands can't be decoded until the live stream sends one of them in full,
// which can take minutes after the start of the demo.
//
// In the demos measured so far, a full packet's command is the player's current live command,
// but that isn't guaranteed, so it never replaces a command the decoder already has.
// No events are dispatched for it, the live stream still dispatches every command.
// If a live command can't be decoded against the seed, the seed is dropped, see dropSeed().
func (p *Parser) handleFullPacketUserCommands(m fullPacketUserCommands) {
	for _, cmd := range m.commands.GetCommands() {
		if cmd == nil || cmd.CmdNumber == nil || cmd.GetPlayerSlot() < 0 || len(cmd.GetData()) == 0 {
			continue
		}

		if p.config.UserCmdParsing == UserCmdParsingButtonsOnly {
			p.seedUserCmdButtons(cmd)
		} else {
			p.seedUserCmd(cmd)
		}
	}
}

// seedUserCmd seeds the decoder of cmd's player with cmd, see handleFullPacketUserCommands().
// A command that can't be decoded is skipped, the live stream reports its own decoding failures.
func (p *Parser) seedUserCmd(cmd *msg.CMsgServerUserCmd) {
	slot := cmd.GetPlayerSlot()

	state := p.userCmdStates[slot]
	if state != nil && state.hasCurrentCommand {
		return
	}

	command := new(msg.CSGOUserCmdPB)

	err := proto.Unmarshal(cmd.GetData(), command)
	if err != nil {
		return
	}

	if deltaData := cmd.GetDeltaData(); len(deltaData) > 0 {
		err = applyUserCmdDelta(command, deltaData)
		if err != nil {
			return
		}
	}

	if state == nil {
		state = &userCmdPlayerState{}
		p.userCmdStates[slot] = state
	}

	state.ring.insert(cmd.GetCmdNumber(), command)
	state.currentCommandNumber = cmd.GetCmdNumber()
	state.hasCurrentCommand = true
	state.seeded = true
}

//nolint:gocognit,nestif,funlen
func (p *Parser) handleUserCommands(m *msg.CSVCMsg_UserCommands) {
	if p.aborted() {
		return
	}

	if !p.config.UserCmdParsing.reconstructsUserCmds() {
		return
	}

	if p.config.UserCmdParsing == UserCmdParsingButtonsOnly {
		p.handleUserCommandButtons(m)
		return
	}

	// Once we see user command messages they become the source of truth for
	// button state, superseding the legacy m_nButtonDownMaskPrev prop (removed
	// in the 2026-07-09 CS2 update, but still present in older demos).
	p.hasUserCmdMessages = true

	for _, cmd := range m.Commands {
		if cmd == nil || cmd.CmdNumber == nil {
			continue
		}

		slot := cmd.GetPlayerSlot()
		if slot < 0 {
			continue
		}

		state := p.userCmdStates[slot]
		if state == nil {
			state = &userCmdPlayerState{}
			p.userCmdStates[slot] = state
		}

		var next *msg.CSGOUserCmdPB
		if data := cmd.GetData(); len(data) > 0 {
			// Full payloads replace the current command snapshot.
			next = &msg.CSGOUserCmdPB{}
			if err := proto.Unmarshal(data, next); err != nil {
				p.eventDispatcher.Dispatch(events.ParserWarn{
					Message: err.Error(),
					Type:    events.WarnTypeUserCommandDeltaDecodeFailed,
				})

				state.dropSeed()

				continue
			}
		} else if len(cmd.GetDeltaData()) > 0 {
			// client.dll resolves a delta against the cached current command
			// number, then validates the command-number ring slot. A modulo
			// collision is not a usable baseline.
			if !state.hasCurrentCommand {
				p.eventDispatcher.Dispatch(events.ParserWarn{
					Message: fmt.Sprintf("user command %d has no baseline for player slot %d", cmd.GetCmdNumber(), slot),
					Type:    events.WarnTypeUserCommandBaselineMissing,
				})

				continue
			}

			requestedBaseline := state.currentCommandNumber
			if cmd.GetCmdNumber() < requestedBaseline {
				p.eventDispatcher.Dispatch(events.ParserWarn{
					Message: fmt.Sprintf("user command %d precedes its current baseline %d for player slot %d", cmd.GetCmdNumber(), requestedBaseline, slot),
					Type:    events.WarnTypeUserCommandBaselineMismatch,
				})

				state.dropSeed()

				continue
			}

			baseline, found := state.ring.get(requestedBaseline)
			if !found {
				p.eventDispatcher.Dispatch(events.ParserWarn{
					Message: fmt.Sprintf("user command %d has a baseline ring mismatch for player slot %d (requested %d)", cmd.GetCmdNumber(), slot, requestedBaseline),
					Type:    events.WarnTypeUserCommandBaselineMismatch,
				})

				state.dropSeed()

				continue
			}

			next = copyUserCmd(baseline)
		} else {
			continue
		}

		if deltaData := cmd.GetDeltaData(); len(deltaData) > 0 {
			if err := applyUserCmdDelta(next, deltaData); err != nil {
				// next is a copy, so a malformed delta cannot mutate the ring
				// baseline. The next full payload can re-establish the stream.
				p.eventDispatcher.Dispatch(events.ParserWarn{
					Message: err.Error(),
					Type:    events.WarnTypeUserCommandDeltaDecodeFailed,
				})

				state.dropSeed()

				continue
			}
		}

		commandNumber := cmd.GetCmdNumber()
		state.ring.insert(commandNumber, next)
		state.currentCommandNumber = commandNumber
		state.hasCurrentCommand = true
		state.seeded = state.seeded && len(cmd.GetData()) == 0

		// Player slots map to controller entities: slot N is entity N+1
		// (getOrCreatePlayerFromControllerEntity relies on the same convention).
		player := p.gameState.playersByEntityID[int(slot)+1]
		p.eventDispatcher.Dispatch(events.UserCmd{
			Player:             player,
			PlayerSlot:         slot,
			CommandNumber:      commandNumber,
			ServerTickExecuted: cmd.GetServerTickExecuted(),
			ClientTick:         cmd.GetClientTick(),
			Command:            next,
		})

		if player == nil {
			continue
		}

		newState := next.GetBase().GetButtonsPb().GetButtonstate1()
		if csPlayer(player).ButtonsPressedState != newState {
			csPlayer(player).ButtonsPressedState = newState
			p.eventDispatcher.Dispatch(events.PlayerButtonsStateUpdate{
				Player:       player,
				ButtonsState: cs.ButtonBitMask(newState),
			})
		}
	}
}

func (p *Parser) handleDemoFileHeader(msg *msg.CDemoFileHeader) {
	if p.aborted() {
		return
	}

	p.header.ClientName = msg.GetClientName()
	p.header.ServerName = msg.GetServerName()
	p.header.GameDirectory = msg.GetGameDirectory()
	p.header.MapName = msg.GetMapName()
	networkProtocol := int(msg.GetPatchVersion())
	p.header.NetworkProtocol = networkProtocol

	if p.source2FallbackGameEventListBin == nil {
		gameEventListBin, err := getGameEventListBinForProtocol(networkProtocol)
		if err != nil {
			panic(fmt.Sprintf("failed to load game event list for protocol %d: %v", networkProtocol, err))
		}

		p.source2FallbackGameEventListBin = gameEventListBin
	}
}
