package common

import (
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/internal/constants"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

func getInt(entity *st.Entity, propName string) int {
	if entity == nil {
		return 0
	}

	return entity.PropertyValueMust(propName).Int()
}

func getUInt64(entity *st.Entity, propName string) uint64 {
	if entity == nil {
		return 0
	}

	return entity.PropertyValueMust(propName).UInt64()
}

func getFloat(entity *st.Entity, propName string) float32 {
	if entity == nil {
		return 0
	}

	return entity.PropertyValueMust(propName).Float()
}

func getFloatIfExists(entity *st.Entity, propName string) (float32, bool) {
	if entity == nil {
		return 0, false
	}

	value, ok := entity.PropertyValue(propName)
	if !ok || value.Any == nil {
		return 0, false
	}

	floatVal, ok := value.Any.(float32)
	if !ok {
		return 0, false
	}

	return floatVal, true
}

func getString(entity *st.Entity, propName string) string {
	if entity == nil {
		return ""
	}

	return entity.PropertyValueMust(propName).String()
}

func getBool(entity *st.Entity, propName string) bool {
	if entity == nil {
		return false
	}

	return entity.PropertyValueMust(propName).BoolVal()
}

// getBoolIfExists returns false if the entity is nil or doesn't have the property (with a value).
func getBoolIfExists(entity *st.Entity, propName string) bool {
	if entity == nil {
		return false
	}

	value, ok := entity.PropertyValue(propName)
	if !ok {
		return false
	}

	b, _ := value.Any.(bool)

	return b
}

// playerByHandleProp returns the player that find returns for the entity handle in the entity's prop,
// nil if the entity is nil, the prop is missing or has no value, or the handle is invalid (e.g. dropped weapons).
func playerByHandleProp(entity *st.Entity, prop string, find func(handle uint64) *Player) *Player {
	if entity == nil {
		return nil
	}

	val, ok := entity.PropertyValue(prop)
	if !ok {
		return nil
	}

	handle, ok := val.Any.(uint64)
	if !ok || handle == constants.InvalidEntityHandleSource2 {
		return nil
	}

	return find(handle)
}
