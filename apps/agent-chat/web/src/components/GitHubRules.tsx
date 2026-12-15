import { GitBranch, Plus, Trash2 } from "lucide-react";
import type { AccessGroup, GitHubAction, GitHubRule, GitHubScope } from "../types/domain";

const actions: Record<GitHubAction, string> = {
  read: "Read",
  push: "Fast-forward push",
  pr_create: "Create PR",
  pr_update: "Update PR",
  pr_review: "Review PR",
  pr_merge: "Merge PR",
  issues: "Manage issues",
  actions: "Run workflows",
  releases: "Publish releases",
  admin: "Repository settings",
};
const scopes: Record<GitHubScope, string> = {
  all: "All repositories",
  repo: "One repository",
  branch: "One branch",
  pr: "One pull request",
};
const available = (scope: GitHubScope) =>
  (Object.keys(actions) as GitHubAction[]).filter((action) => {
    if (scope === "pr") return ["read", "pr_update", "pr_review", "pr_merge"].includes(action);
    if (scope === "branch") return action === "read" || action === "push" || action.startsWith("pr_");
    return true;
  });

export function rulesOf(group?: AccessGroup): GitHubRule[] {
  if (group?.github?.length) return group.github;
  return group?.git_push ? [{ scope: "branch", ...group.git_push, actions: ["push"] }] : [];
}

export function ruleTitle(rule: GitHubRule) {
  if (rule.scope === "all") return "All repositories";
  return [
    rule.repository || "Repository",
    ...(rule.scope === "branch" || rule.scope === "pr" ? [rule.branch || "Branch"] : []),
    ...(rule.scope === "pr" ? ["PR #" + (rule.pull_request || "…")] : []),
  ].join(" · ");
}

export function RuleSummary({ rule }: { rule: GitHubRule }) {
  return (
    <small className="group-scope">
      <GitBranch size={13} /> {ruleTitle(rule)} · {rule.actions.map((a) => actions[a]).join(", ")}
    </small>
  );
}

export function cleanRule(rule: GitHubRule): GitHubRule {
  return {
    scope: rule.scope,
    repository: rule.scope === "all" ? undefined : rule.repository?.trim(),
    branch: rule.scope === "branch" || rule.scope === "pr" ? rule.branch?.trim() : undefined,
    pull_request: rule.scope === "pr" ? rule.pull_request : undefined,
    actions: rule.actions,
  };
}

export function incomplete(rule: GitHubRule) {
  return (
    !rule.actions.length ||
    (rule.scope !== "all" && !rule.repository?.trim()) ||
    ((rule.scope === "branch" || rule.scope === "pr") && !rule.branch?.trim()) ||
    (rule.scope === "pr" && (!Number.isSafeInteger(rule.pull_request) || (rule.pull_request ?? 0) <= 0))
  );
}

function blankRule(scope: GitHubScope = "repo"): GitHubRule {
  return { scope, repository: "", actions: [] };
}

export function GitHubRules({
  rules,
  change,
}: {
  rules: GitHubRule[];
  change: (rules: GitHubRule[]) => void;
}) {
  return (
    <section className="group-permission">
      <label className="group-line">
        <GitBranch size={17} />
        <span>GitHub access</span>
        <input
          type="checkbox"
          checked={rules.length > 0}
          onChange={(e) => change(e.target.checked ? [blankRule("all")] : [])}
        />
      </label>
      {rules.length > 0 && (
        <div className="github-rules">
          <small>Each rule adds access. Narrower rules do not cancel a broader grant.</small>
          {rules.map((rule, index) => {
            const options = available(rule.scope);
            const complete = options.every((a) => rule.actions.includes(a));
            const update = (patch: Partial<GitHubRule>) =>
              change(rules.map((r, i) => (i === index ? { ...r, ...patch } : r)));
            const toggle = (action: GitHubAction, enabled: boolean) =>
              update({
                actions: enabled ? [...rule.actions, action] : rule.actions.filter((a) => a !== action),
              });
            return (
              <fieldset className="github-rule" key={index}>
                <legend>Rule {index + 1}</legend>
                <div className="rule-heading">
                  <label>
                    Scope
                    <select
                      value={rule.scope}
                      onChange={(e) => {
                        const scope = e.target.value as GitHubScope;
                        update({ scope, actions: rule.actions.filter((a) => available(scope).includes(a)) });
                      }}
                    >
                      {Object.entries(scopes).map(([k, label]) => (
                        <option key={k} value={k}>
                          {label}
                        </option>
                      ))}
                    </select>
                  </label>
                  <button
                    type="button"
                    className="plain"
                    aria-label={"Remove rule " + (index + 1)}
                    onClick={() => change(rules.filter((_, i) => i !== index))}
                  >
                    <Trash2 size={15} />
                  </button>
                </div>
                {rule.scope !== "all" && (
                  <label>
                    Repository
                    <input
                      required
                      maxLength={140}
                      spellCheck={false}
                      autoCapitalize="none"
                      placeholder="owner/repository"
                      value={rule.repository ?? ""}
                      onChange={(e) => update({ repository: e.target.value })}
                    />
                  </label>
                )}
                {(rule.scope === "branch" || rule.scope === "pr") && (
                  <div className={rule.scope === "pr" ? "two-fields" : ""}>
                    <label>
                      {rule.scope === "pr" ? "Target branch" : "Branch"}
                      <input
                        required
                        maxLength={200}
                        spellCheck={false}
                        autoCapitalize="none"
                        placeholder="main"
                        value={rule.branch ?? ""}
                        onChange={(e) => update({ branch: e.target.value })}
                      />
                    </label>
                    {rule.scope === "pr" && (
                      <label>
                        PR number
                        <input
                          required
                          type="number"
                          min={1}
                          step={1}
                          max={Number.MAX_SAFE_INTEGER}
                          placeholder="42"
                          value={rule.pull_request ?? ""}
                          onChange={(e) =>
                            update({ pull_request: e.target.value ? Number(e.target.value) : undefined })
                          }
                        />
                      </label>
                    )}
                  </div>
                )}
                <div className="rule-action-bar">
                  <strong>Operations</strong>
                  <button
                    className="rule-select"
                    type="button"
                    onClick={() => update({ actions: complete ? [] : options })}
                  >
                    {complete ? "Clear all" : "Select all"}
                  </button>
                </div>
                <div className="rule-operations">
                  {options.map((action) => (
                    <label key={action}>
                      <input
                        type="checkbox"
                        checked={rule.actions.includes(action)}
                        onChange={(e) => toggle(action, e.target.checked)}
                      />
                      {actions[action]}
                    </label>
                  ))}
                </div>
                {rule.scope === "all" && (
                  <small className="rule-warning">
                    Applies across every GitHub repository the client can access.
                  </small>
                )}
                {rule.scope === "pr" && (
                  <small>
                    Use the base branch that receives the changes. This rule cannot grant a branch push.
                  </small>
                )}
                {rule.scope === "branch" && (
                  <small>For PR operations, this is the base branch. Branch names are case-sensitive.</small>
                )}
              </fieldset>
            );
          })}
          <button
            type="button"
            className="secondary"
            disabled={rules.length >= 64}
            onClick={() => change([...rules, blankRule()])}
          >
            <Plus size={15} /> Add rule
          </button>
          <small>These rules guide connected clients. GitHub and host permissions still apply.</small>
        </div>
      )}
    </section>
  );
}
