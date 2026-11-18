"use client";

import { useSyncExternalStore } from "react";

function subscribe(onChange: () => void) {
  window.addEventListener("resize", onChange);
  return () => window.removeEventListener("resize", onChange);
}

export function useStackedWorkspace() {
  return useSyncExternalStore(subscribe, () => window.innerWidth < 1024, () => true);
}
