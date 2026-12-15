import { useEffect, useRef, useState, type ReactNode } from "react";
import { Copy, Download, Film, Music, X, ZoomIn, ZoomOut } from "lucide-react";
import { formatBytes, type Attachment } from "../types/domain";
import { useBackdropDismiss } from "../hooks/useBackdropDismiss";

type Notify = (message: string) => void;

async function copyPath(att: Attachment, notify: Notify) {
  if (!att.local_path) return;
  try {
    await navigator.clipboard.writeText(att.local_path);
    notify(`Copied path for ${att.name}`);
  } catch {
    notify("Clipboard write unavailable");
  }
}

export function MediaAttachment({ file, notify, fallback }: {
  file: Attachment;
  notify: Notify;
  fallback: ReactNode;
}) {
  const [failed, setFailed] = useState(false);
  const [preview, setPreview] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const image = file.kind === "image" && /^image\/(png|jpeg|gif|webp|avif|bmp|x-icon)$/i.test(file.content_type);
  const video = file.kind === "video" && file.content_type.startsWith("video/");
  const audio = file.kind === "audio" && file.content_type.startsWith("audio/");
  if (failed || (!image && !video && !audio)) return <>{fallback}</>;
  const name = file.name;
  return (
    <div className={image ? "att-image-card" : audio ? "att-media-card att-audio-card" : "att-media-card"}>
      {image && (
        <button type="button" className="att-image-btn" title={`View ${name} (${formatBytes(file.size)})`}
          aria-label={"View " + name} ref={trigger} onClick={() => setPreview(true)}>
          <img src={file.url} alt={name} loading="lazy" decoding="async" onError={() => setFailed(true)} />
        </button>
      )}
      {video && <video className="att-video" controls preload="metadata" src={file.url} />}
      <div className="att-media-bar">
        {audio && <Music size={12} />}
        {video && <Film size={12} />}
        {image ? (
          <button type="button" className="att-media-name media-open" title={name} onClick={() => setPreview(true)}>
            {name}
          </button>
        ) : <span className="att-media-name" title={name}>{name}</span>}
        <span className="att-media-size mono">{formatBytes(file.size)}</span>
        {file.local_path && (
          <button type="button" className="icon-btn" title={"Copy local path for " + name}
            onClick={() => void copyPath(file, notify)}>
            <Copy size={12} />
          </button>
        )}
        <a className="icon-btn" title={"Download " + name} href={file.url} download={name}>
          <Download size={13} />
        </a>
      </div>
      {audio && <audio className="att-audio" controls preload="metadata" src={file.url} />}
      {preview && (
        <ImagePreview file={file} notify={notify} close={() => {
          setPreview(false);
          trigger.current?.focus({ preventScroll: true });
        }} />
      )}
    </div>
  );
}

function ImagePreview({ file, notify, close }: { file: Attachment; notify: Notify; close: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [actual, setActual] = useState(false);
  const dismiss = useBackdropDismiss(close);
  useEffect(() => {
    const node = dialog.current!;
    node.showModal();
    return () => node.close();
  }, []);
  return (
    <dialog className="lightbox-dialog media-preview" ref={dialog} aria-label={file.name}
      onCancel={e => { e.preventDefault(); close(); }} {...dismiss}>
      <div className="lightbox-bar">
        <div className="media-name">
          <div className="lightbox-title">{file.name}</div>
          <div className="lightbox-sub mono">{formatBytes(file.size)}</div>
        </div>
        <div className="media-controls">
          <button className="icon-btn" type="button" aria-label={actual ? "Fit image" : "Actual size"}
            title={actual ? "Fit image" : "Actual size"} onClick={() => setActual(!actual)}>
            {actual ? <ZoomOut size={16} /> : <ZoomIn size={16} />}
          </button>
          {file.local_path && (
            <button type="button" className="btn" title="Copy path" aria-label="Copy path"
              onClick={() => void copyPath(file, notify)}>
              <Copy size={14} /><span>Copy path</span>
            </button>
          )}
          <a className="btn btn-primary" href={file.url} download={file.name}
            aria-label="Download original" title="Download original">
            <Download size={14} /><span>Download original</span>
          </a>
          <button type="button" className="icon-btn" aria-label="Close preview" onClick={close}>
            <X size={17} />
          </button>
        </div>
      </div>
      <div className={"lightbox-stage" + (actual ? " actual" : "")}>
        <img src={file.url} alt={file.name} />
      </div>
    </dialog>
  );
}
