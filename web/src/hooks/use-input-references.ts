"use client";

import { useEffect, useState } from "react";
import { getAllergens, getClinicalMarkers, getCuisines, getEnums, getNutritionMarkers, getRegions, getSpecialCareConditions } from "@/lib/api";
import type { Allergen, ClinicalMarker, Cuisine, ReferenceEnums, Region, SpecialCareCondition } from "@/lib/types";

type References = {
  allergens: Allergen[];
  markers: ClinicalMarker[];
  nutritionMarkers: string[];
  enums: ReferenceEnums;
  regions: Region[];
  cuisines: Cuisine[];
  conditions: SpecialCareCondition[];
};

const empty: References = { allergens: [], markers: [], nutritionMarkers: [], enums: {}, regions: [], cuisines: [], conditions: [] };

export function useInputReferences() {
  const [data, setData] = useState<References>(empty);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let active = true;
    Promise.all([getAllergens(), getClinicalMarkers(), getEnums(), getRegions(), getCuisines(), getSpecialCareConditions(), getNutritionMarkers()])
      .then(([allergens, markers, enums, regions, cuisines, conditions, nutritionMarkers]) => {
        if (active) setData({ allergens, markers, enums, regions, cuisines, conditions, nutritionMarkers });
      })
      .catch(() => {
        if (active) setError("Reference choices could not be loaded. Retry before submitting so allergies and other choices can be checked.");
      })
      .finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [attempt]);

  function retry() {
    setError("");
    setLoading(true);
    setAttempt((value) => value + 1);
  }

  return { ...data, loading, error, retry };
}
