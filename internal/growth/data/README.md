# WHO calculation reference inventory

Retrieved 2026-12-05. Copyright holder: World Health Organization, as identified by both pinned package DESCRIPTION files. Package authors and contributors are retained in anthro-DESCRIPTION and anthroplus-DESCRIPTION. Original table files are unmodified. The calculator selects rows and derives results at runtime.

These files come from the official WorldHealthOrganization repositories. The evidence for reuse is the upstream package declaration, not a separate licence attached to each numerical row. No conflicting notice was found in the nine raw tables. This records the evidence and does not decide combined-product compatibility.

- anthro revision b776d8a12b1c97369c748b561159fd2ec4f4db58: GPL-3; full original licence in LICENSE.md.
- anthroplus revision 7cfcdb39026e9a55de55732bc3cf14c82261bcf7: GPL (>= 3); full original licence in LICENSE-anthroplus.md.
- Both packages identify version 1.1.0.9000. Revisions identify the selected data.
- Metadata and licence files are byte-for-byte copies. The licence text's Free Software Foundation copyright identifies its author; the package declaration supplies WHO attribution.

## Use and distribution boundaries

The Go equations implement documented mathematics. No upstream R code is compiled into the application. Unmodified upstream R code runs separately to produce synthetic verification vectors, with a source receipt. Importing data still requires preserving applicable terms; independent implementation does not erase those terms.

GPL version 3 distinguishes private/non-conveyed operation from conveying copies. Network interaction alone without transfer of a copy is not conveyance. Conveying embedded tables, a combined application or an object image requires assessment of applicable notice, licence and corresponding-source obligations (sections 0, 2 and 4-6). This change embeds both licence texts and attribution, exposed to authenticated operators at GET /api/growth/reference. It does not establish a corresponding-source distribution arrangement or resolve whole-application licence compatibility. No publication or deployment has been performed.

WHO's [website dataset terms](https://www.who.int/about/policies/publishing/data-policy/terms-and-conditions) describe conditional public-health reuse with modification, promotion and endorsement restrictions. They do not replace the more specific package declarations here. The [data.who.int terms](https://data.who.int/about/data/terms-and-conditions) do not establish a licence for other hosts. Desktop Anthro/AnthroPlus software agreements apply to different products.

No WHO logo, chart artwork, manual prose or SAS/STATA sample dataset is embedded here. Tests cite three independently published numeric worked examples, without copying figures or explanatory prose. The chart implementation has a separate inventory and terms assessment. Clinical authorization does not decide source licensing. This is a third-party implementation; no WHO endorsement is claimed.

## Exact table inventory

Each URL below identifies the unmodified source at its pinned revision. Startup checks enforce hashes, sex-specific axes, counts and finite LMS coefficients.

| File | Declaration | SHA-256 | Source |
| --- | --- | --- | --- |
| bmianthro.txt | GPL-3 | 78a4364e99303114fb2c458d28d64c6d10ac33832a5d5b2d437bc5cea1c93a0d | [original](https://raw.githubusercontent.com/WorldHealthOrganization/anthro/b776d8a12b1c97369c748b561159fd2ec4f4db58/data-raw/growthstandards/bmianthro.txt) |
| hcanthro.txt | GPL-3 | e794e46f06b91223ad2c6435148dc08794a1d75b67613a652c3151201a98bf7c | [original](https://raw.githubusercontent.com/WorldHealthOrganization/anthro/b776d8a12b1c97369c748b561159fd2ec4f4db58/data-raw/growthstandards/hcanthro.txt) |
| lenanthro.txt | GPL-3 | 709f7a11881451daf7820f022d363d5bdb93746b5361d6bd9218af6ff838e0c2 | [original](https://raw.githubusercontent.com/WorldHealthOrganization/anthro/b776d8a12b1c97369c748b561159fd2ec4f4db58/data-raw/growthstandards/lenanthro.txt) |
| weianthro.txt | GPL-3 | bc15a6a623dd1d5beaeed1497666332aa54bc4ccd15ff9658c487d79694ab77b | [original](https://raw.githubusercontent.com/WorldHealthOrganization/anthro/b776d8a12b1c97369c748b561159fd2ec4f4db58/data-raw/growthstandards/weianthro.txt) |
| wfhanthro.txt | GPL-3 | 0050d31041c2f7d4f8a34f27e8066fd73a24806835b9e4a0de1a7ee46d54d582 | [original](https://raw.githubusercontent.com/WorldHealthOrganization/anthro/b776d8a12b1c97369c748b561159fd2ec4f4db58/data-raw/growthstandards/wfhanthro.txt) |
| wflanthro.txt | GPL-3 | ad470cf41b147bd2a16026e57fd17968df7bf746b9f0bf2ff85df95239643778 | [original](https://raw.githubusercontent.com/WorldHealthOrganization/anthro/b776d8a12b1c97369c748b561159fd2ec4f4db58/data-raw/growthstandards/wflanthro.txt) |
| bfawho2007.txt | GPL (>= 3) | 70ef3260df08e48ce560c28cff4e733db78fb952cbd881eba63c9d3a15f38a6a | [original](https://raw.githubusercontent.com/WorldHealthOrganization/anthroplus/7cfcdb39026e9a55de55732bc3cf14c82261bcf7/data-raw/growthstandards/bfawho2007.txt) |
| hfawho2007.txt | GPL (>= 3) | 9ac02aa4908f8ec3c6ba2362a4c7e1356043408b2873548ca22eedc016c235ad | [original](https://raw.githubusercontent.com/WorldHealthOrganization/anthroplus/7cfcdb39026e9a55de55732bc3cf14c82261bcf7/data-raw/growthstandards/hfawho2007.txt) |
| wfawho2007.txt | GPL (>= 3) | 9234dc640ba54001a9afd42ef15ab675b211a721c8f3c0a07c3431fd9cea0e1c | [original](https://raw.githubusercontent.com/WorldHealthOrganization/anthroplus/7cfcdb39026e9a55de55732bc3cf14c82261bcf7/data-raw/growthstandards/wfawho2007.txt) |
