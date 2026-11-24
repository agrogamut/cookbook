"use client";

import { useState } from "react";
import { useStackedWorkspace } from "@/hooks/use-stacked-workspace";
import { search, ApiError } from "@/lib/api";
import type { ChildProfile, EngineResult } from "@/lib/types";
import { ProfileForm } from "@/components/profile-form";
import { ResultsTable } from "@/components/results-table";
import { WhyThisResultSheet } from "@/components/why-this-result-sheet";
import { UnscreenedAllergenAlert } from "@/components/unscreened-allergen-alert";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Skeleton } from "@/components/ui/skeleton";
import { PageHeader } from "@/components/page-header";
import {
  ResizableHandle, ResizablePanel, ResizablePanelGroup,
} from "@/components/ui/resizable";

export default function EngineConsolePage() {
  const stacked = useStackedWorkspace();
  const [result, setResult] = useState<EngineResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function handleSearch(profile: ChildProfile) {
    setLoading(true);
    setError(null);
    try {
      setResult(await search(profile));
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "The search failed. Check that the API server is running.");
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="flex h-full flex-col">
      <PageHeader
        title="Engine console"
        description="Enter a child profile and search. Age is the only required field."
      />
      {/* react-resizable-panels v4 names the axis `orientation`, and reads a bare number
          as pixels -- sizes are given as percentage strings so the split stays
          proportional rather than pinning the form to 26px. */}
      <ResizablePanelGroup orientation={stacked ? "vertical" : "horizontal"} className="min-h-0 flex-1">
        <ResizablePanel defaultSize={stacked ? "65%" : "38%"} minSize={stacked ? "45%" : "26%"} maxSize={stacked ? "80%" : "60%"}>
          <div className={stacked ? "h-full pb-3" : "h-full pr-4"}>
            <ProfileForm onSubmit={handleSearch} loading={loading} />
          </div>
        </ResizablePanel>
        <ResizableHandle withHandle />
        <ResizablePanel defaultSize={stacked ? "35%" : "62%"}>
          <section className={`h-full overflow-y-auto ${stacked ? "pt-3" : "pl-4"}`}>
            {error && (
              <Alert variant="destructive" className="mb-4">
                <AlertTitle>Search failed</AlertTitle>
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            )}

            {!loading && result?.unscreened_allergens && (
              <UnscreenedAllergenAlert groups={result.unscreened_allergens} />
            )}

            {loading && (
              <div className="space-y-2">
                <Skeleton className="h-8 w-full" />
                <Skeleton className="h-8 w-full" />
                <Skeleton className="h-8 w-full" />
              </div>
            )}

            {!loading && result?.recipe_hold && (
              <Alert><AlertTitle>Specialist review required</AlertTitle><AlertDescription>{result.recipe_hold.message}</AlertDescription></Alert>
            )}
            {!loading && result && !result.recipe_hold && result.recipes.length === 0 && (
              <Alert>
                <AlertTitle>No recipes matched</AlertTitle>
                <AlertDescription>
                  Every step is recorded in &quot;Why this result&quot; -- open it to see which step
                  emptied the pool.
                </AlertDescription>
              </Alert>
            )}

            {!loading && result && result.recipes.length > 0 && (
              <div className="space-y-3">
                <div className="flex items-center justify-between border-b pb-2">
                  <span className="font-mono text-xs uppercase tracking-wide text-muted-foreground">
                    Results
                  </span>
                  <div className="flex items-center gap-3">
                    <span className="font-mono text-xs text-muted-foreground">
                      {result.recipes.length} recipes &middot; target {result.active_target}
                    </span>
                    <WhyThisResultSheet result={result} />
                  </div>
                </div>
                <ResultsTable recipes={result.recipes} />
              </div>
            )}

            {!loading && !result && !error && (
              <div className="rounded border border-dashed p-6 text-sm text-muted-foreground">
                <p>No query run yet.</p>
                <p className="mt-1 text-xs">
                  Choose an age in months and press Search. Optional controls filter, rank,
                  or record context as described beside each field.
                </p>
              </div>
            )}
          </section>
        </ResizablePanel>
      </ResizablePanelGroup>
    </div>
  );
}
