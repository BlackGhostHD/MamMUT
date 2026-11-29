package analyzer

import "testing"

func TestCommunityLabelUsesFeatureWhenCommonRootIsGeneric(t *testing.T) {
	members := []GraphNode{
		{Path: "src/main/webapp/app/course/a.ts"},
		{Path: "src/main/webapp/app/course/b.ts"},
		{Path: "src/main/java/de/tum/cit/aet/artemis/exercise/C.java"},
		{Path: "src/main/java/de/tum/cit/aet/artemis/exercise/D.java"},
	}
	if got := communityLabel(members); got != "course + exercise" {
		t.Fatalf("communityLabel() = %q, want course + exercise", got)
	}
}

func TestCommunityLabelKeepsSpecificCommonPrefix(t *testing.T) {
	members := []GraphNode{
		{Path: "src/main/java/de/tum/cit/aet/artemis/account/A.java"},
		{Path: "src/main/java/de/tum/cit/aet/artemis/account/B.java"},
	}
	want := "src/main/java/de/tum/cit/aet/artemis/account"
	if got := communityLabel(members); got != want {
		t.Fatalf("communityLabel() = %q, want %q", got, want)
	}
}
