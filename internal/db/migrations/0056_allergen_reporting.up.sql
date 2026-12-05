UPDATE gap_register SET
 area='Provider recipe allergen coverage',
 source_table='recipe_master,recipe_ingredient_mapping,allergen_tag_vocabulary,ingredient_allergen_override',
 source_column='allergen_tags,ingredient_allergen_tag,ingredient_id',
 description='Declared groups with no matching provider recipe association through the existing tag bridge or documented ingredient override. Catalogue-only tags, fallback ingredient matches and current case-source policies are reported separately and do not close this gap. Matching evidence is incomplete and does not establish allergen-free recipes; GAP-006 remains separate.',
 affected_rows=(SELECT count(*) FROM allergen_mapping a
   LEFT JOIN allergen_tag_vocabulary v USING(allergen_group)
   WHERE NOT EXISTS (SELECT 1 FROM recipe_master r WHERE
     (v.corpus_tag IS NOT NULL AND (r.allergen_tags ILIKE '%' || v.corpus_tag || '%'
       OR EXISTS (SELECT 1 FROM recipe_ingredient_mapping m WHERE m.recipe_id=r.recipe_id
         AND m.ingredient_allergen_tag ILIKE '%' || v.corpus_tag || '%')))
     OR EXISTS (SELECT 1 FROM recipe_ingredient_mapping m
       JOIN ingredient_allergen_override o USING(ingredient_id)
       WHERE m.recipe_id=r.recipe_id AND o.allergen_group=a.allergen_group))),
 measured_by='importer',
 ui_behaviour='Keep declarations selectable and preserve child data. Show provider-recipe coverage gaps beside results and report catalogue, fallback and current case-policy associations separately. Never equate a NULL bridge or a nonzero association count with complete screening.',
 resolution_path='Obtain source-qualified provider recipe or ingredient mappings for the remaining groups, verify the matching path with positive and negative controls, and retain raw unknowns and provider review flags. Product labels, cross-contact and individual clinical scope need their own evidence.'
WHERE gap_id='GAP-017';
