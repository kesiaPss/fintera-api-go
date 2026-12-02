package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAgingBucketIndexBoundaries(t *testing.T) {
	assert.Equal(t, AgingBucketOneToThirty, AgingBucketIndex(1))
	assert.Equal(t, AgingBucketOneToThirty, AgingBucketIndex(30))
	assert.Equal(t, AgingBucketThirtyOneToSixty, AgingBucketIndex(31))
	assert.Equal(t, AgingBucketThirtyOneToSixty, AgingBucketIndex(60))
	assert.Equal(t, AgingBucketSixtyOneToNinety, AgingBucketIndex(61))
	assert.Equal(t, AgingBucketSixtyOneToNinety, AgingBucketIndex(90))
	assert.Equal(t, AgingBucketNinetyPlus, AgingBucketIndex(91))
	assert.Equal(t, AgingBucketNinetyPlus, AgingBucketIndex(400))
}
