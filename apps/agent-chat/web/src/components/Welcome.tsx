import { ArrowRight, Layers, UserPlus } from "lucide-react";
import type { Room } from "../types/domain";

export function Welcome({
  room,
  owner,
  invite,
  work,
}: {
  room: Pick<Room, "title" | "topic" | "min_role" | "archived">;
  owner: boolean;
  invite: () => void;
  work: () => void;
}) {
  return (
    <div className="welcome">
      <svg className="org-art" viewBox="0 0 350 158" aria-hidden="true">
        <defs>
          <pattern id="points" width="15" height="15" patternUnits="userSpaceOnUse">
            <circle fill="currentColor" opacity=".38" cx="4" cy="4" r=".92" />
          </pattern>
          <radialGradient id="soft">
            <stop stopColor="white" />
            <stop offset="1" stopColor="white" stopOpacity="0" />
          </radialGradient>
          <mask id="fade">
            <ellipse fill="url(#soft)" cx="175" cy="80" rx="175" ry="100" />
          </mask>
          <g id="branch">
            <path
              d="M175 56v9q0 12-12 12h-62q-12 0-12 12v19m86-43q0 12 12 12h62q12 0 12 12v19m-86-43v43"
              stroke="currentColor"
              fill="none"
              strokeWidth="1.7"
            />
          </g>
        </defs>
        <ellipse cx="175" cy="80" rx="152" ry="72" fill="var(--signal-accent-soft)" mask="url(#fade)" />
        <rect width="350" height="158" fill="url(#points)" mask="url(#fade)" />
        <use href="#branch" opacity=".75" />
        <image href="/hakengaisya.svg" x="147" y="6" width="56" height="56" />
        {[89, 175, 261].map((x, i) => (
          <g key={x} transform={"translate(" + (x - 21) + ",98)"}>
            <rect
              width="42"
              height="40"
              rx="12"
              stroke="var(--hairline-strong)"
              fill="var(--room-surface)"
            />
            <g
              transform="translate(11,10)"
              stroke={["var(--mint)", "var(--signal-accent)", "var(--gold)"][i]}
              strokeWidth="1.8"
              strokeLinecap="round"
              strokeLinejoin="round"
              fill="none"
            >
              {i === 0 ? (
                <path d="m6 5-5 5 5 5m8-10 5 5-5 5m-2-13L8 18" />
              ) : i === 1 ? (
                <path d="M1 5h2m4 0h11M1 10h2m4 0h11M1 15h2m4 0h8" />
              ) : (
                <>
                  <circle cx="10" cy="10" r="8.5" />
                  <path d="m6 10 3 3 5-6" />
                </>
              )}
            </g>
          </g>
        ))}
      </svg>
      <h2>{room.title}</h2>
      <p>{room.topic || "Start a conversation with the people assigned to this channel."}</p>
      <div className="form-buttons">
        {owner && room.min_role !== "owner" && !room.archived && (
          <button className="primary" onClick={invite}>
            <UserPlus />
            Invite member
          </button>
        )}
        <button className="secondary" onClick={work}>
          <Layers />
          View work
          <ArrowRight />
        </button>
      </div>
    </div>
  );
}
