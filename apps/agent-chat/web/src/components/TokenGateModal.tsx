import React, { useState } from "react";
import { KeyRound } from "lucide-react";
import { getStoredToken } from "../api/client";

interface TokenGateModalProps {
  appName?: string;
  onSubmit: (token: string) => void;
}

export const TokenGateModal: React.FC<TokenGateModalProps> = ({ appName, onSubmit }) => {
  const [token, setToken] = useState("");
  const displayAppName = appName || "Hakengaisya";

  return (
    <div className="modal-backdrop">
      <div className="modal-card narrow" role="dialog" aria-modal="true" aria-label="Workspace access">
        <div className="modal-head">
          <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
            <KeyRound size={16} color="var(--signal-accent)" />
            <h2>Connect to {displayAppName}</h2>
          </div>
        </div>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (token.trim()) onSubmit(token.trim());
          }}
        >
          <div className="modal-body">
            {getStoredToken() && (
              <p role="alert">
                {getStoredToken().startsWith("hkd_")
                  ? "This desktop session has expired. Open Hakengaisya from the desktop to sign in again."
                  : "This key is no longer valid. Ask the owner for a new invitation."}
              </p>
            )}
            <p style={{ marginTop: 0, fontSize: 13, color: "var(--ink-secondary)" }}>
              Enter your personal access key. Owners can open the desktop app or use the key in the
              database's <code>.owner</code> file.
            </p>
            <input
              type="password"
              autoComplete="off"
              aria-label="Personal access key"
              className="input mono"
              placeholder="Personal access key"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              autoFocus
            />
          </div>
          <div className="modal-foot">
            <button type="submit" className="btn btn-primary" disabled={!token.trim()}>
              Connect
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
