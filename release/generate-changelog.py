#!/usr/bin/env python3

# ------------------------------------------------------------------------------------------
# Generate "CHANGELOG.md" from "release-notes.txt" following "Keep a Changelog" conventions.
# ------------------------------------------------------------------------------------------

import re
import sys

HEADER = """# Changelog

All notable changes to this project will be documented in this file.

The format is based on Keep a Changelog, and this project adheres to Semantic Versioning.
"""

SECTION_ORDER = ["Added", "Changed", "Deprecated", "Removed", "Fixed", "Security"]

CATEGORY_MAP = {
	"Feature": ("Added", False),
	"UI": ("Changed", True),
	"API": ("Changed", True),
	"Docs": ("Changed", True),
	"Internal": ("Changed", True),
	"Fix": ("Fixed", False),
	"Security": ("Security", False),
}

def parse_releases(text):
	releases = []
	current = None

	for raw_line in text.splitlines():
		line = raw_line.strip()
		m_rel = re.match(r"^===\s*RELEASE:\s*(\S+)\s*===$", line)

		if m_rel:

			if current:
				releases.append(current)

			current = {
				"tag": m_rel.group(1),
				"date": "",
				"sections": {
					s: [] for s in SECTION_ORDER
				},
			}

			continue

		if not current:
			continue

		m_date = re.match(r"^\*\*Release date:\*\*\s*(\d{4}-\d{2}-\d{2})$", line)

		if m_date:
			current["date"] = m_date.group(1)
			continue

		m_bullet = re.match(r"^-\s*\*\*([A-Za-z]+):\*\*\s*(.+)$", line)

		if m_bullet:
			category = m_bullet.group(1)
			description = m_bullet.group(2)
			section, keep_prefix = CATEGORY_MAP.get(category, ("Changed", True))
			item = ("- **" + category + ":** " + description) if keep_prefix else ("- " + description)
			current["sections"][section].append(item)

	if current:
		releases.append(current)

	return releases

def render_changelog(releases):
	# Reverse chronological order (newest release first)
	revision = list(reversed(releases))
	out = [HEADER.rstrip(), ""]

	for release in revision:
		version = release["tag"].lstrip("v")
		out.append("## " + version + " - " + release['date'])
		out.append("")

		for section in SECTION_ORDER:
			items = release["sections"][section]

			if items:
				out.append("### " + section)
				out.append("")
				out.extend(items)
				out.append("")

	return "\n".join(out)

if __name__ == "__main__":
	sys.stdout.reconfigure(line_buffering=True)
	path = sys.argv[1] if len(sys.argv) > 1 else "release-notes.txt"

	with open(path, encoding="utf-8") as f:
		releases = parse_releases(f.read())

	print(render_changelog(releases))
