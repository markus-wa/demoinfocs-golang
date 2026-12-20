package cs

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestKnifeTypeByName(t *testing.T) {
	assert.Equal(t, KnifeTypeKarambit, KnifeTypeByName("knife_karambit"), "'knife_karambit' should map to KnifeTypeKarambit")
	assert.Equal(t, KnifeTypeBayonet, KnifeTypeByName("bayonet"), "'bayonet' should map to KnifeTypeBayonet")
	assert.Equal(t, KnifeTypeBayonet, KnifeTypeByName("weapon_bayonet"), "'weapon_bayonet' should map to KnifeTypeBayonet")
	assert.Equal(t, KnifeTypeTalon, KnifeTypeByName("knife_widowmaker"), "'knife_widowmaker' should map to KnifeTypeTalon")
	assert.Equal(t, KnifeTypeDefault, KnifeTypeByName("knife"), "'knife' should map to KnifeTypeDefault")
	assert.Equal(t, KnifeTypeUnknown, KnifeTypeByName("knife_unknown_future_knife"), "unknown knife names should map to KnifeTypeUnknown")
	assert.Equal(t, KnifeTypeUnknown, KnifeTypeByName("ak47"), "non-knife names should map to KnifeTypeUnknown")
}

func TestKnifeTypeString(t *testing.T) {
	assert.Equal(t, "Shadow Daggers", KnifeTypeShadowDaggers.String(), "KnifeTypeShadowDaggers should be named correctly")
	assert.Equal(t, "Classic Knife", KnifeTypeClassic.String(), "KnifeTypeClassic should be named correctly")
	assert.Equal(t, "Kukri Knife", KnifeTypeKukri.String(), "KnifeTypeKukri should be named correctly")
	assert.Equal(t, "KnifeType(0)", KnifeTypeUnknown.String(), "KnifeTypeUnknown should have a fallback name")
	assert.Equal(t, "KnifeType(999)", KnifeType(999).String(), "unknown knife types should have a fallback name")
}

func TestKnifeTypeIndexMappingCompleteness(t *testing.T) {
	// Every knife in equipmentIndexMapping (index >= 500, excluding the novelty
	// knifegg and knife_ghost items) should have a knifeTypeIndexMapping entry
	// so knife details can always be resolved from the item definition index.
	for itemIndex, eqType := range equipmentIndexMapping {
		if eqType != EqKnife {
			continue
		}

		if itemIndex < 500 {
			continue
		}

		knifeType, ok := knifeTypeIndexMapping[itemIndex]
		assert.True(t, ok, "index %d should have a knifeTypeIndexMapping entry", itemIndex)
		assert.NotEqual(t, KnifeTypeUnknown, knifeType, "index %d should map a known knife type", itemIndex)
	}
}

func TestKnifeTypesValues(t *testing.T) {
	for name, knifeType := range knifeTypes {
		assert.NotEqual(t, KnifeTypeUnknown, knifeType, "name %q should map to a known knife type", name)
	}
}

func TestKnifeTypeByItemIndex(t *testing.T) {
	k, ok := KnifeTypeByItemIndex(507)
	assert.True(t, ok)
	assert.Equal(t, KnifeTypeKarambit, k, "507 is weapon_knife_karambit")

	_, ok = KnifeTypeByItemIndex(41)
	assert.False(t, ok, "the novelty knifegg isn't mapped")

	_, ok = KnifeTypeByItemIndex(7)
	assert.False(t, ok, "7 is weapon_ak47, not a knife")
}
