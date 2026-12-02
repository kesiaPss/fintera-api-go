package models

// Aging bucket indices shared by every consumer that classifies days past
// due: the overdue report export (buckets 1-30, 31-60, 61-90 and 90+) and the
// payments stats aging panel, which folds 61-90 into its 90+ bucket. Keeping
// the boundaries here makes export and panel agree by construction.

// Aging bucket indices, in ascending severity.
const (
	AgingBucketOneToThirty = iota
	AgingBucketThirtyOneToSixty
	AgingBucketSixtyOneToNinety
	AgingBucketNinetyPlus
)

// AgingBucketIndex maps whole days past due to a shared bucket index.
// Boundaries are inclusive at the lower edge: 30 -> one-to-thirty,
// 31 -> thirty-one-to-sixty, 60 -> thirty-one-to-sixty, 61 -> sixty-one-to-ninety,
// 90 -> sixty-one-to-ninety and 91 -> ninety-plus.
func AgingBucketIndex(days int) int {
	switch {
	case days <= 30:
		return AgingBucketOneToThirty
	case days <= 60:
		return AgingBucketThirtyOneToSixty
	case days <= 90:
		return AgingBucketSixtyOneToNinety
	default:
		return AgingBucketNinetyPlus
	}
}
