"use client";

import { useEffect, useRef, useState } from "react";

const maxPhotoBytes = 8 * 1024 * 1024;
const photoTypes = ["image/png", "image/jpeg", "image/webp"];

export function useBookPhoto() {
  const [photo, setPhoto] = useState<{ dataUri: string; name: string } | null>(null);
  const [caption, setCaption] = useState("");
  const [error, setError] = useState("");
  const [reading, setReading] = useState(false);
  const [inputKey, setInputKey] = useState(0);
  const reader = useRef<FileReader | null>(null);
  const revision = useRef(0);

  useEffect(() => () => {
    revision.current++;
    reader.current?.abort();
  }, []);

  function invalidate() {
    revision.current++;
    reader.current?.abort();
    reader.current = null;
    setPhoto(null);
    setError("");
    setReading(false);
  }

  function clear() {
    invalidate();
    setCaption("");
    setInputKey((key) => key + 1);
  }

  function read(file: File) {
    invalidate();
    if (!photoTypes.includes(file.type)) {
      setError(`${file.type || "That file"} cannot be printed. Use PNG, JPEG or WebP.`);
      return;
    }
    if (file.size > maxPhotoBytes) {
      setError(`${(file.size / 1048576).toFixed(1)} MB is over the 8 MB limit.`);
      return;
    }
    const current = revision.current;
    const next = new FileReader();
    reader.current = next;
    setReading(true);
    next.onload = () => {
      // A removed upload or another child's selection must never finish into this form.
      if (current !== revision.current) return;
      setPhoto({ dataUri: String(next.result), name: file.name });
      setReading(false);
    };
    next.onerror = () => {
      if (current !== revision.current) return;
      setError("Could not read that file. Remove it or choose another file.");
      setReading(false);
    };
    next.readAsDataURL(file);
  }

  return { photo, caption, setCaption, error, reading, inputKey, clear, read };
}
