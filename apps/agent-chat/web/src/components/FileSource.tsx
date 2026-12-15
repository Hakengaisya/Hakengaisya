import { useEffect, useState, type ReactNode } from "react";
import { getStoredToken } from "../api/client";
import type { Attachment } from "../types/domain";

// Object URLs keep bearer keys out of links, downloads and browser history.
export function FileSource({
  file,
  children,
}: {
  file: Attachment;
  children: (att: Attachment) => ReactNode;
}) {
  const [url, set] = useState("");
  const [failed, fail] = useState(false);
  useEffect(() => {
    const ctrl = new AbortController();
    let object = "";
    const load = async () => {
      const r = await fetch("/api/v1/attachments/" + encodeURIComponent(file.id), {
        signal: ctrl.signal,
        headers: { Authorization: "Bearer " + getStoredToken() },
      });
      if (!r.ok) throw Error();
      const data = await r.blob();
      const blob =
        /^(image\/(png|jpeg|gif|webp|avif|bmp|x-icon)|audio\/[\w.+-]+|video\/[\w.+-]+|application\/pdf)$/i.test(
          data.type,
        )
          ? data
          : data.slice(0, data.size, "application/octet-stream");
      if (!ctrl.signal.aborted) {
        object = URL.createObjectURL(blob);
        set(object);
      }
    };
    void load().catch(() => {
      if (!ctrl.signal.aborted) fail(true);
    });
    return () => {
      ctrl.abort();
      if (object) URL.revokeObjectURL(object);
    };
  }, [file.id]);
  return url ? (
    children({ ...file, url })
  ) : (
    <span className="muted">
      {failed ? "Unavailable" : "Loading"} · {file.name}
    </span>
  );
}
