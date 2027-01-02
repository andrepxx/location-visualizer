#!/usr/bin/env python3

# ------------------------------------------------------------------------
# Generate "release-notes.md" from the current repository's Git changelog.
# Requires a running instance of Ollama and our own custom model.
# ------------------------------------------------------------------------

import json
import os
import re
import subprocess
import sys
import urllib.error
import urllib.request

MODEL = "andrepxx/qwen4-35b-coder-quantized"
OLLAMA_URL = "http://localhost:11434/api/generate"
FALLBACK_BULLET = "- **Internal:** General maintenance (e. g. dependency updates, miscellaneous small bugfixes)."

SKIP_TAGS = {"v1.2.0"}
HEADER_RE = re.compile(r"^===\s*RELEASE:\s*(\S+)\s*===$")

PROMPT_TEMPLATE = """You are generating release notes for a self-hosted Go / JavaScript mapping application called location-visualizer.
Summarize ALL {count} git commit(s) below into a complete, user-friendly Markdown bulleted list.

Rules:
- Every single commit below that changes code, UI, API, behaviour, security, or documentation MUST be covered by at least one bullet. Do not drop features or fixes.
- Ignore lines/commits that ONLY increment or update the version number.
- If all commits are strictly version bumps with zero other changes, output ONLY:
  - **Internal:** Maintenance and version bump.
- Order bullets from most user-facing to most internal:
  1. **Feature:** (new capabilities, formats, CLI/server features)
  2. **UI:** (interface, map interaction, CSS/visual changes)
  3. **API:** (HTTP endpoints, metrics, permissions, server config)
  4. **Security:** (authentication, permissions, cryptographic/safety hardening)
  5. **Fix:** (bug fixes, race conditions, leaks, error handling)
  6. **Docs:** (README, protocol/format specs, tutorials, typos in docs)
  7. **Internal:** (refactoring, dependency updates, Makefile, comments)
- Use imperative mood (e.g., "- **Feature:** Add support for...").
- Tag Go standard library / dependency / refactoring / code-organization / OpenGraph-generator changes as **Internal:** (not **UI:** or **Feature:**).
- Tag Prometheus metrics, HTTP status handling, and file format naming / schema changes as **API:**.
- Tag protocol specifications and README/markdown edits as **Docs:**, and combine multiple README edits into a single bullet.
- End every bullet point with a single period.
- Output ONLY the "- **Category:** ..." lines. No intro, no outro, no sub-bullets.

Commits:
--- BEGIN COMMITS ---
{commits}
--- END COMMITS ---"""

# Matches "- **Category:** text" OR "- **Category**: text"
LINE_RE = re.compile(
	r"^\s*[*\u2022-]\s+\*\*(Feature|UI|API|Security|Fix|Docs|Internal):?\*\*:?\s*(.+)$",
	re.IGNORECASE,
)

def run_git(*args):

	result = subprocess.run(
		["git", *args],
		capture_output=True,
		text=True,
		check=True,
	)

	return result.stdout

def query_ollama(prompt):

	payload = json.dumps({
		"model": MODEL,
		"prompt": prompt,
		"stream": False,
		"think": False,
	}).encode("utf-8")

	req = urllib.request.Request(
		OLLAMA_URL,
		data=payload,
		headers={"Content-Type": "application/json"},
		method="POST",
	)

	try:

		with urllib.request.urlopen(req, timeout=300) as resp:
			data = json.loads(resp.read().decode("utf-8"))

	except (urllib.error.URLError, TimeoutError) as ex:
		print("Error connecting to Ollama at " + OLLAMA_URL + ": " + str(ex), file=sys.stderr)
		sys.exit(1)

	if "error" in data:
		print("Ollama API error: " + str(data["error"]), file=sys.stderr)
		sys.exit(1)

	return data.get("response", "")

def extract_bullets(raw_response):
	cleaned = re.sub(r"<think>.*?</think>", "", raw_response, flags=re.DOTALL)
	bullets = []

	for raw_line in cleaned.splitlines():
		m = LINE_RE.match(raw_line)

		if m:
			category = m.group(1).capitalize()

			if category in ("Ui", "Api"):
				category = category.upper()

			description = m.group(2).strip()
			bullets.append("- **" + category + ":** " + description)

	return "\n".join(bullets) if bullets else FALLBACK_BULLET

def load_existing_tags(path):

	if not path or not os.path.isfile(path):
		return set()

	existing = set()

	with open(path, encoding="utf-8") as f:

		for line in f:
			m = HEADER_RE.match(line.strip())

			if m:
				existing.add(m.group(1))

	return existing

def main():
	notes_file = sys.argv[1] if len(sys.argv) > 1 else None
	existing_tags = load_existing_tags(notes_file)

	if notes_file and existing_tags:
		print("Loaded " + str(len(existing_tags)) + " existing release(s) from " + notes_file, file=sys.stderr)

	tag_output = run_git(
		"for-each-ref",
		"--sort=creatordate",
		"--format=%(creatordate:short)|%(refname:short)",
		"refs/tags",
	)

	if notes_file:
		parent_dir = os.path.dirname(notes_file)

		if parent_dir:
			os.makedirs(parent_dir, exist_ok=True)

		out_stream = open(notes_file, "a", encoding="utf-8")
	else:
		out_stream = sys.stdout

	prev_tag = ""
	new_count = 0

	try:

		for line in tag_output.splitlines():

			if not line.strip():
				continue

			tag_date, tag = line.split("|", 1)

			if tag in SKIP_TAGS:
				continue

			commit_range = (prev_tag + ".." + tag) if prev_tag else tag
			prev_tag = tag

			if tag in existing_tags:
				continue

			commits = run_git("log", commit_range, "--reverse", "--format==== Commit %h ===%n%B").strip()
			commit_count = commits.count("=== Commit ")

			if not commits:
				continue

			print("Generating release notes for " + tag + " (" + tag_date + ", " + str(commit_count) + " commits) ...", file=sys.stderr)
			prompt = PROMPT_TEMPLATE.format(count=commit_count, commits=commits)
			raw_response = query_ollama(prompt)
			changes = extract_bullets(raw_response)

			if notes_file and out_stream.tell() > 0:
				out_stream.write("\n")

			out_stream.write("=== RELEASE: " + tag + " ===\n")
			out_stream.write("**Release date:** " + tag_date + "\n\n")
			out_stream.write("**Changes:**\n")
			out_stream.write(changes + "\n")

			if not notes_file:
				out_stream.write("\n")

			out_stream.flush()
			new_count += 1
	finally:

		if notes_file:
			out_stream.close()

	if notes_file:
		print("Appended " + str(new_count) + " new release(s) to " + notes_file, file=sys.stderr)


if __name__ == "__main__":
	sys.stdout.reconfigure(line_buffering=True)
	main()
