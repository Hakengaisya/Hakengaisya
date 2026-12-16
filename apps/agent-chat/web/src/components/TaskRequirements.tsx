const kinds = {
  implementation: "Implementation",
  debugging: "Debugging",
  testing: "Testing",
  "code-review": "Code review",
  research: "Research",
  "technical-product-design": "Product design",
} as const;
const levels = { routine: "Routine", standard: "Standard", complex: "Complex" } as const;
export type TaskRequirements = {
  task_type: keyof typeof kinds;
  difficulty: keyof typeof levels;
};

export function requirementsLabel(value: TaskRequirements) {
  return kinds[value.task_type] + " · " + levels[value.difficulty];
}

export function readRequirements(form: FormData) {
  const task_type = form.get("workType");
  const difficulty = form.get("workDifficulty");
  form.delete("workType");
  form.delete("workDifficulty");
  return { task_type, difficulty };
}

export function RequirementsForm({ original }: { original?: TaskRequirements }) {
  return (
    <div className="task-requirements">
      <label>
        Work type
        <select className="input" name="workType" defaultValue={original?.task_type ?? "implementation"}>
          {Object.entries(kinds).map(([key, title]) => <option key={key} value={key}>{title}</option>)}
        </select>
      </label>
      <label>
        Difficulty
        <select className="input" name="workDifficulty" defaultValue={original?.difficulty ?? "standard"}>
          {Object.entries(levels).map(([key, title]) => <option key={key} value={key}>{title}</option>)}
        </select>
      </label>
    </div>
  );
}
