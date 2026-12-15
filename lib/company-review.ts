import { check, isText } from './validate.ts';

export interface ReviewPolicy {
  mode: 'cross_review' | 'human_only';
  required_count: number;
  pass_ratio: number;
  reviewers?: string[];
  require_owner_note?: boolean;
  require_owner_evidence?: boolean;
}

export interface PeerVote {
  member: string;
  decision: 'approve' | 'changes';
  note: string;
  evidence: string;
  revision: number;
}

export interface ReviewState {
  review_policy?: ReviewPolicy;
  review_votes?: PeerVote[];
  review_revision?: number;
  review_outcome?: 'passed' | 'failed' | 'pending';
  signed_by?: string;
}

export function normalizePolicy(policy?: ReviewPolicy): ReviewPolicy {
  if (policy === undefined) return { mode: 'cross_review', required_count: 1, pass_ratio: 100 };
  check(policy && ['cross_review', 'human_only'].includes(policy.mode), 'Choose a review mode');
  check(
    Object.keys(policy).every((k) =>
      [
        'mode',
        'required_count',
        'pass_ratio',
        'reviewers',
        'require_owner_note',
        'require_owner_evidence',
      ].includes(k),
    ),
    'Unknown review policy field',
  );
  const {
    mode,
    required_count,
    pass_ratio,
    reviewers,
    require_owner_note,
    require_owner_evidence,
  } = policy;
  for (const flag of [require_owner_note, require_owner_evidence]) {
    check(
      flag === undefined || typeof flag === 'boolean',
      'Owner review settings must be booleans',
    );
  }
  check(
    Number.isSafeInteger(required_count) && required_count >= 1 && required_count <= 100,
    'Choose 1 to 100 reviewers',
  );
  check(
    Number.isSafeInteger(pass_ratio) && pass_ratio >= 1 && pass_ratio <= 100,
    'Set a whole approval percentage from 1 to 100',
  );
  if (mode === 'human_only') {
    check(
      required_count === 1 && pass_ratio === 100 && reviewers === undefined,
      'Human-only review requires one owner decision',
    );
  }
  if (reviewers !== undefined) {
    check(
      Array.isArray(reviewers) &&
        reviewers.length >= required_count &&
        reviewers.length <= 100 &&
        reviewers.every((id) => isText(id) && id.length <= 100) &&
        new Set(reviewers).size === reviewers.length,
      'Choose enough distinct reviewers',
    );
  }
  return {
    mode,
    required_count,
    pass_ratio,
    ...(reviewers ? { reviewers: [...reviewers].sort() } : {}),
    ...(require_owner_note ? { require_owner_note: true } : {}),
    ...(require_owner_evidence ? { require_owner_evidence: true } : {}),
  };
}

export function reviewResult(state: ReviewState) {
  const votes = state.review_votes ?? [];
  const policy = state.review_policy;
  if (!policy || votes.length < policy.required_count) return 'pending';
  const yes = votes.filter((v) => v.decision === 'approve').length;
  return yes * 100 >= policy.pass_ratio * votes.length ? 'passed' : 'failed';
}

export function needsPeerVotes(state: ReviewState) {
  const p = state.review_policy;
  return (
    p?.mode === 'cross_review' &&
    (p.required_count > 1 || !!p.reviewers || !!state.review_votes?.length)
  );
}

export function peerEligible(
  state: ReviewState & { worker: string },
  member: string,
  sameContext: boolean,
) {
  const p = state.review_policy;
  return (
    p?.mode === 'cross_review' &&
    member !== state.worker &&
    !sameContext &&
    (!p.reviewers || p.reviewers.includes(member))
  );
}

export function recordPeerVote(
  state: ReviewState,
  member: string,
  revision: number,
  previous: number | undefined,
  vote: Pick<PeerVote, 'decision' | 'note' | 'evidence'> | null,
) {
  const votes = state.review_votes ?? [];
  const old = votes.find((v) => v.member === member);
  check((old?.revision ?? 0) === (previous ?? 0), 'This vote changed. Refresh before acting.');
  check(state.review_policy?.mode === 'cross_review', 'This task requires human review');
  check(vote || old, 'There is no vote to withdraw');
  check(
    old || votes.length < state.review_policy.required_count,
    'All reviewer positions are filled',
  );
  state.review_votes = votes.filter((v) => v.member !== member);
  if (vote) state.review_votes.push({ member, revision, ...vote });
  state.review_revision = revision;
  state.review_outcome = reviewResult(state);
}
