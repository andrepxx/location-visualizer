#!/usr/bin/env python3

# -------------------------------------------------------------------------------------------
# Publish GitHub releases from tagged commits, taking release notes from "release-notes.txt".
# -------------------------------------------------------------------------------------------

import json
import os
import re
import subprocess
import sys
import time

SLEEP_SECONDS = 30
HEADER_RE = re.compile(r"^===\s*RELEASE:\s*(\S+)\s*===$")

def github_cli(*args):

	result = subprocess.run(
		["gh", *args],
		capture_output=True,
		text=True,
	)

	if result.returncode != 0:
		joint_args = ' '.join(args)
		err_result = result.stderr.strip()
		print("Error running gh " + joint_args + ": " + err_result, file=sys.stderr)
		sys.exit(result.returncode)

	return result.stdout


def parse_notes_file(text):
	releases = []
	current_tag = None
	current_lines = []

	for raw_line in text.splitlines():
		match = HEADER_RE.match(raw_line.strip())

		if match:

			if current_tag is not None:
				body = "\n".join(current_lines).strip()

				if body:
					releases.append((current_tag, body))

			current_tag = match.group(1)
			current_lines = []

		elif current_tag is not None:
			current_lines.append(raw_line)

	if current_tag is not None:
		body = "\n".join(current_lines).strip()

		if body:
			releases.append((current_tag, body))

	return releases


def main():
	notes_file = sys.argv[1] if len(sys.argv) > 1 else "release-notes.txt"

	if not os.path.isfile(notes_file):
		print("File not found: " + notes_file, file=sys.stderr)
		sys.exit(1)

	with open(notes_file, encoding="utf-8") as f:
		releases = parse_notes_file(f.read())

	if not releases:
		print("No release entries found in: " + notes_file, file=sys.stderr)
		sys.exit(1)

	raw_existing = github_cli("release", "list", "--limit", "200", "--json", "tagName")
	existing_releases = {item["tagName"] for item in json.loads(raw_existing)}

	for tag, body in releases:

		if tag in existing_releases:
			print("Skipping " + tag + " (release already exists on GitHub)")
			continue

		print("Publishing release " + tag + " ...")

		github_cli(
			"release",
			"create",
			tag,
			"--verify-tag",
			"--title",
			tag,
			"--notes",
			body,
			"--latest=false",
		)

		time.sleep(SLEEP_SECONDS)

	latest_tag = releases[-1][0]
	print("Marking " + latest_tag + " as latest release...")
	github_cli("release", "edit", latest_tag, "--latest")


if __name__ == "__main__":
	sys.stdout.reconfigure(line_buffering=True)
	main()
