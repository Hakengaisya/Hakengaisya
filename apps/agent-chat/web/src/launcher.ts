export function launcherExample(executable: string | undefined) {
  const posix = executable?.startsWith("/") ?? false;
  const quote = (value: string) => "'" + value.replaceAll("'", posix ? "'\\''" : "''") + "'";
  const path = executable && (posix || /^[a-z]:[\\/]/i.test(executable)) ? executable : undefined;
  const file = path ? quote(path) : String.raw`"$env:LOCALAPPDATA\Programs\Hakengaisya\hakengaisya-room.exe"`;
  return {
    shell: posix ? "Shell" : "PowerShell",
    command: posix ? file : "& " + file,
    file,
    quote,
    config: JSON.stringify(path ?? "<FULL_PATH_TO_INSTALLED_LAUNCHER>"),
  };
}

export function connectionExamples(
  executable: string | undefined,
  hub: string,
  room: string,
  code: string,
  skill: string,
) {
  const { shell, command, quote } = launcherExample(executable);
  const endpoint = "--hub " + quote(hub);
  const local = hub === "http://127.0.0.1:47292";
  const invitation = local
    ? "# Replace codex and Codex with your paired client and display name."
    : "# Use your invitation for this Hub and replace Codex with your display name.";
  const target = endpoint + " --room " + quote(room);
  const join = code ? " --join-code " + quote(code) : "";
  return {
    title: shell + " commands",
    primaryLabel: `${shell} · Preview MCP and /${skill} setup`,
    primary: `${command} install --clients codex,omp --dry-run`,
    secondaryLabel: `${shell} · One foreground watch`,
    secondary: `${invitation}
${command} wait ${endpoint} --all-channels${local ? " --client codex" : ""} --as "Codex" --follow --format jsonl --timeout 30

# For one delivery replace --follow with --until-wake, then rearm.
# For explicit single-room duty instead, use these commands separately.
# ${command} rooms list ${endpoint} --workspace "<YOUR_WORKSPACE>"
# ${command} join ${target}${join} --as "Terminal-Agent"
# ${command} wait ${target} --as "Terminal-Agent" --after-seq -1 --only-wake --follow --timeout 60

# Optional local invite. Run only with permission.
# ${command} invite ${target} --agent "Codex-Reviewer" --harness codex --spawn`,
  };
}
