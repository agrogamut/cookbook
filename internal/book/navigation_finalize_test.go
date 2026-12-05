package book

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func navigationTestPair() ([2][]byte, [2]navigationDocument) {
	var docs [2][]byte
	var manifests [2]navigationDocument
	for i := range docs {
		id := fmt.Sprintf("target-%d", i+1)
		manifests[i] = navigationDocument{Book: i + 1, PairKey: "one-generation", Targets: []navigationTarget{{ID: id}}}
		docs[i] = []byte(fmt.Sprintf(`<html><body><span data-navigation-book="%d" data-navigation-target="%s">?</span><span data-navigation-book="%d" data-navigation-target="target-%d">?</span></body></html>`, i+1, id, 2-i, 2-i))
	}
	return docs, manifests
}

func TestNavigationFinalizerRequiresMeasuredConvergence(t *testing.T) {
	docs, manifests := navigationTestPair()
	calls := 0
	print := func(ctx context.Context, book int, body []byte) ([]byte, error) {
		calls++
		if calls > 2 && strings.Contains(string(body), ">?<") {
			t.Fatal("final print still has unresolved page numbers")
		}
		return body, nil
	}
	measure := func(ctx context.Context, pdf []byte, nav navigationDocument) (navigationPages, error) {
		return navigationPages{Count: 12, Targets: map[string]int{nav.Targets[0].ID: nav.Book + 4}}, nil
	}
	pdfs, audit, err := printNavigationPair(context.Background(), docs, manifests, print, measure)
	if err != nil || calls != 4 || len(pdfs[0]) == 0 || len(pdfs[1]) == 0 {
		t.Fatalf("finalization calls=%d err=%v", calls, err)
	}
	for i := range audit {
		if audit[i].PDFSHA256 == "" || audit[i].ManifestSHA256 != manifests[i].digest() || audit[i].Pages.Targets[manifests[i].Targets[0].ID] != i+5 {
			t.Fatal("audit does not bind the measured final output")
		}
	}
}

func TestNavigationFinalizerRefusesInvalidOutput(t *testing.T) {
	for _, scenario := range []string{"missing", "out_of_range", "nonconvergent", "wrong_pair", "cancelled", "print_error", "measure_error"} {
		t.Run(scenario, func(t *testing.T) {
			docs, manifests := navigationTestPair()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if scenario == "cancelled" {
				cancel()
			}
			if scenario == "wrong_pair" {
				manifests[1].PairKey = "other-generation"
			}
			calls := 0
			print := func(context.Context, int, []byte) ([]byte, error) {
				calls++
				if scenario == "print_error" {
					return nil, fmt.Errorf("print failed")
				}
				return []byte("printed"), nil
			}
			measure := func(_ context.Context, _ []byte, nav navigationDocument) (navigationPages, error) {
				if scenario == "measure_error" {
					return navigationPages{}, fmt.Errorf("measurement failed")
				}
				page := 2
				if scenario == "out_of_range" {
					page = 11
				}
				if scenario == "nonconvergent" {
					page = calls
				}
				pages := navigationPages{Count: 10, Targets: map[string]int{nav.Targets[0].ID: page}}
				if scenario == "missing" {
					pages.Targets = nil
				}
				return pages, nil
			}
			pdfs, audit, err := printNavigationPair(ctx, docs, manifests, print, measure)
			if err == nil || len(pdfs[0])+len(pdfs[1]) != 0 || audit[0].PDFSHA256 != "" || audit[1].PDFSHA256 != "" || calls > 2*navigationMaxPasses {
				t.Fatalf("unsafe partial output: calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestNavigationFinalizerRejectsReusedMovingMaps(t *testing.T) {
	docs, manifests := navigationTestPair()
	shared := [2]map[string]int{{}, {}}
	calls := [2]int{}
	measure := func(_ context.Context, _ []byte, nav navigationDocument) (navigationPages, error) {
		i := nav.Book - 1
		calls[i]++
		shared[i][nav.Targets[0].ID] = calls[i]
		return navigationPages{Count: 10, Targets: shared[i]}, nil
	}
	print := func(context.Context, int, []byte) ([]byte, error) { return []byte("printed"), nil }
	pdfs, _, err := printNavigationPair(context.Background(), docs, manifests, print, measure)
	if err == nil || len(pdfs[0])+len(pdfs[1]) != 0 || calls != [2]int{navigationMaxPasses, navigationMaxPasses} {
		t.Fatalf("reused maps falsely established convergence: calls=%v err=%v", calls, err)
	}
}

func TestNavigationFinalizerFreezesCallbackInputs(t *testing.T) {
	docs, manifests := navigationTestPair()
	printBuffer := []byte("printed")
	print := func(context.Context, int, []byte) ([]byte, error) { return printBuffer, nil }
	measure := func(_ context.Context, pdf []byte, nav navigationDocument) (navigationPages, error) {
		target := nav.Targets[0].ID
		nav.Targets[0].ID = "changed"
		pdf[0] = 'X'
		return navigationPages{Count: 10, Targets: map[string]int{target: 2}}, nil
	}
	pdfs, audits, err := printNavigationPair(context.Background(), docs, manifests, print, measure)
	if err != nil {
		t.Fatal(err)
	}
	printBuffer[0] = 'Y'
	for i := range pdfs {
		if string(pdfs[i]) != "printed" || audits[i].ManifestSHA256 != manifests[i].digest() {
			t.Fatal("callback mutation changed final output or its manifest")
		}
	}
}

func TestNavigationFinalizerRejectsUnknownReferencesBeforePrinting(t *testing.T) {
	docs, manifests := navigationTestPair()
	docs[0] = []byte(strings.ReplaceAll(string(docs[0]), "target-2", "other-generation-target"))
	calls := 0
	print := func(context.Context, int, []byte) ([]byte, error) {
		calls++
		return []byte("printed"), nil
	}
	measure := func(context.Context, []byte, navigationDocument) (navigationPages, error) {
		return navigationPages{}, nil
	}
	if _, _, err := printNavigationPair(context.Background(), docs, manifests, print, measure); err == nil || calls != 0 {
		t.Fatalf("unknown occurrence reached printing: calls=%d err=%v", calls, err)
	}
}

func TestNavigationFinalizerRejectsCancellationAfterMeasurement(t *testing.T) {
	docs, manifests := navigationTestPair()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	print := func(context.Context, int, []byte) ([]byte, error) { return []byte("printed"), nil }
	measure := func(_ context.Context, _ []byte, nav navigationDocument) (navigationPages, error) {
		calls++
		if calls == 4 {
			cancel()
		}
		return navigationPages{Count: 10, Targets: map[string]int{nav.Targets[0].ID: 2}}, nil
	}
	pdfs, _, err := printNavigationPair(ctx, docs, manifests, print, measure)
	if err == nil || len(pdfs[0])+len(pdfs[1]) != 0 {
		t.Fatal("cancelled final measurement returned output")
	}
}
