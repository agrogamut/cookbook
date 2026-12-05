import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";

export function UnscreenedAllergenAlert({ groups }: { groups: string[] }) {
  if (groups.length === 0) return null;
  return (
    <Alert variant="destructive" className="mb-4">
      <AlertTitle className="font-mono text-xs uppercase">
        Provider recipe matching unavailable
      </AlertTitle>
      <AlertDescription className="space-y-1 text-sm">
        <p>
          <span className="font-mono">{groups.join(", ")}</span>{" "}
          {groups.length === 1 ? "has" : "have"} no supported provider recipe matching
          path. Current case-source policies are assessed separately and may exclude
          individual recipes. Catalogue tags and fallback ingredient coverage are separate.
        </p>
        <p className="text-xs">
          Tagging remains incomplete. These counts do not establish allergen-free results.
          Review ingredients, product labels and cross-contact evidence before use.
        </p>
      </AlertDescription>
    </Alert>
  );
}
