package models

import "testing"

// 새 종류까지 코드·문자열 왕복과 DTO 전체 키가 계약과 일치하는지 고정한다.
func TestReactionCodesRoundTrip(t *testing.T) {
	pairs := map[ReactionType]Reaction{
		REACTION_LIKE: REACTIONS.LIKE, REACTION_BEST: REACTIONS.BEST,
		REACTION_FACEPALM: REACTIONS.FACEPALM, REACTION_HMM: REACTIONS.HMM,
		REACTION_LAUGH: REACTIONS.LAUGH, REACTION_CELEBRATE: REACTIONS.CELEBRATE,
		REACTION_FIRE: REACTIONS.FIRE, REACTION_SUPPORT: REACTIONS.SUPPORT,
		REACTION_SAD: REACTIONS.SAD, REACTION_EYES: REACTIONS.EYES,
		REACTION_THUMBSUP: REACTIONS.THUMBSUP,
		REACTION_LOVE:     REACTIONS.LOVE,
		REACTION_CLAP:     REACTIONS.CLAP,
		REACTION_WOW:      REACTIONS.WOW,
		REACTION_THANKS:   REACTIONS.THANKS,
		REACTION_PERFECT:  REACTIONS.PERFECT,
		REACTION_ROCKET:   REACTIONS.ROCKET,
		REACTION_IDEA:     REACTIONS.IDEA,
		REACTION_CAMERA:   REACTIONS.CAMERA,
		REACTION_COFFEE:   REACTIONS.COFFEE,
	}
	if len(ReactionCodeList) != len(pairs) {
		t.Fatalf("ReactionCodeList has %d entries, want %d", len(ReactionCodeList), len(pairs))
	}
	for code, value := range pairs {
		parsed, err := ParseReaction(value)
		if err != nil || parsed != code {
			t.Fatalf("ParseReaction(%q) = %d, %v; want %d", value, parsed, err, code)
		}
		if got := code.APIValue(); got != value {
			t.Fatalf("ReactionType(%d).APIValue() = %q, want %q", code, got, value)
		}
	}
	if _, err := ParseReaction("downvote"); err == nil {
		t.Fatal("ParseReaction should reject unknown reactions")
	}
	if REACTION_EYES != 10 || REACTION_COFFEE != 20 {
		t.Fatalf("stored codes moved: eyes=%d coffee=%d", REACTION_EYES, REACTION_COFFEE)
	}
}

// 집계 SQL은 ReactionCodeList 순서로 컬럼을 만들므로 Scan 대상도 같은 순서여야 한다.
func TestReactionScanTargetsFollowCodeOrder(t *testing.T) {
	var scanned ReactionCountsDTO
	targets := scanned.ScanTargets()
	if len(targets) != len(ReactionCodeList) {
		t.Fatalf("ScanTargets has %d entries, want %d", len(targets), len(ReactionCodeList))
	}
	counts := NewReactionCounts()
	for i, code := range ReactionCodeList {
		*targets[i].(*uint) = uint(code)
		counts[code] = uint(code)
	}
	if scanned != counts.DTO() {
		t.Fatalf("scan order differs from DTO: %+v != %+v", scanned, counts.DTO())
	}
}
