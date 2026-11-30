# Book release generations

New book releases are stored with a shared generation ID. A family can download a book only while both books in that generation are approved and belong to the same registration and child. The family list chooses the newest fully approved generation. A newer incomplete or rejected generation does not combine with an older one.

Releases created before migration 0054 have no trusted generation ID. They remain stored and visible to authorized staff, but family downloads are unavailable. Matching generations are not inferred from timestamps or IDs. Any reconciliation requires a separately reviewed source of generation identity.

The migration adds a private generation table and requires the application database role to access it. Verify the effective role and its row-level security behavior before rollout. Stop or isolate older API instances before enabling the new behavior: older code does not enforce the paired download check, and it creates unpaired releases. Deploy the matching API and frontend before restoring traffic. A newer frontend with an older API withholds downloads because the pair verification field is absent.

The down migration preserves release rows and PDF bytes but discards generation associations. Restoring an older application after rollback would also restore its less restrictive download behavior. Do not treat rollback as preserving the paired-access guarantee.

Approval is per book. A complete approved pair proves shared generation identity, not clinical currency or revocation status. The existing lifecycle has no explicit revocation or supersession mechanism.
