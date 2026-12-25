# scope.awk - the inference half of changes: auto
# (enginekit/pipelineaffected, ankra-rctc5p.47).
#
# POSIX awk only, for the reasons graph.awk gives: busybox awk in the
# checkout image, mawk and gawk on Linux, the BSD awk a laptop has.
#
# Usage: awk -v data=<data directory> -f scope.awk <files> <targets>
#
# <files> is the tracked file list; <targets> is the targets data file. A
# target line whose ecosystem is "script" names a stage whose inputs are
# inferred: "<key><TAB>script<TAB><index>:<working directory>", with the
# stage's script in <data>/script.<index>. Every other line is printed
# unchanged; each script line is replaced by what the stage's script was
# found to read:
#
#   <key><TAB>prefix<TAB>dir:<directory>   any change under the directory
#   <key><TAB>file<TAB><path>              a change to the file
#   <key><TAB>go<TAB>dir:<directory>/...   the Go dependency graph of it
#   <key><TAB>pnpm<TAB>dir:<directory>     the pnpm dependency graph of it
#   <key><TAB>all<TAB><reason>             the inputs cannot be narrowed
#   <key><TAB>why<TAB><summary>            what the inputs are, for people
#
# What the script reads is read from what it runs, not from a guess about
# what it means: the directory each command runs in (the stage's working
# directory, then every cd, pushd, make -C, pnpm --dir and the like), the
# Makefile targets it builds and their prerequisites and recipes, the
# repository scripts it runs and what they run in turn, and the tracked
# files and directories named on the command lines of the commands that
# read files. A command that reads its whole working directory - a build
# tool, a test runner, anything this program does not know - makes that
# directory an input. Every rule errs toward running the stage:
#
#   - a command run in the repository root that names no narrower path, a
#     cd to a directory the script computes, a command named by a variable
#     the program cannot resolve, a script outside the repository or one
#     that is not tracked, eval, a Makefile target only a pattern rule or a
#     computed prerequisite makes, and a script that reads nothing the
#     program can see all answer "all": the stage runs;
#   - a sourced script moves the shell that sources it, and a function that
#     changes directory moves the shell where it is called: what runs after
#     such a call runs in a directory the program does not know;
#   - in a directory the program does not know, a word that could name a
#     tracked file answers "all", and so does a script or a package.json
#     that cannot be read;
#   - the Go and pnpm dependency graphs of the directories a Go or pnpm
#     command runs in are added to that directory, so a change in a package
#     the stage imports from elsewhere in the repository reaches it.
#
# Shell variables assigned a literal path, and the "directory of this
# script" idioms, are followed; make variables assigned a literal value, and
# those a make command line overrides, are substituted.

BEGIN {
	FS = "\n"
	files_name = ARGV[1]
	targets_name = ARGV[2]
	root_marker = "@ROOT@"
	maximum_units = 400
	maximum_depth = 12
	maximum_why = 6
	split("echo printf mkdir rm rmdir cp mv ln touch chmod chown test [ [[ true false : exit return set unset export readonly local declare typeset trap shift wait sleep date mktemp basename dirname realpath readlink pwd tee head tail wc sort uniq tr cut od sha256sum sha1sum sha512sum md5sum shasum base64 tar gzip gunzip zip unzip xz zstd curl wget jq yq printenv id whoami uname nproc which type hash kill ps cat sed awk grep egrep fgrep diff cmp seq expr let read getopts alias ulimit umask file stat du df ls readelf objdump nm strip install apk apt-get apt yum dnf microdnf update-ca-certificates git openssl gpg ssh-keygen envsubst break continue postgres pg_ctl pg_isready initdb createdb dropdb psql redis-server redis-cli mysqld mysql mongod nats-server etcd minio crane skopeo oras cosign rclone aws gcloud az doctl cd pushd popd rustup pip pip3 gem command builtin source . sudo nohup nice time env exec timeout xargs", inert_words, " ")
	for (index_ in inert_words) {
		is_inert[inert_words[index_]] = 1
	}
	split("if then else elif fi do done while until for in case esac ! { } select function", keyword_words, " ")
	for (index_ in keyword_words) {
		is_keyword[keyword_words[index_]] = 1
	}
	split("node nodejs python python3 python2 ruby perl php tsx ts-node Rscript lua", interpreter_words, " ")
	for (index_ in interpreter_words) {
		is_interpreter[interpreter_words[index_]] = 1
	}
	split("pytest tox nox poetry uv pipenv mvn mvnw gradle gradlew bazel bazelisk sbt dotnet swift xcodebuild cmake ctest ninja meson rustc vitest jest playwright cypress next vite turbo nx lerna deno bun npx", project_words, " ")
	for (index_ in project_words) {
		is_project_tool[project_words[index_]] = 1
	}
}

FILENAME == files_name {
	if ($0 == "") {
		next
	}
	tracked[$0] = 1
	directory = dir_name($0)
	if (base_name($0) == "go.mod") {
		is_go_module[directory] = 1
	}
	if (base_name($0) == "package.json" && !has_segment($0, "node_modules")) {
		is_pnpm_project[directory] = 1
	}
	is_go_file = $0 ~ /\.go$/
	while (directory != ".") {
		if ((directory in tracked_directory) && (!is_go_file || (directory in has_go_below))) {
			break
		}
		tracked_directory[directory] = 1
		if (is_go_file) {
			has_go_below[directory] = 1
		}
		directory = dir_name(directory)
	}
	next
}

FILENAME == targets_name {
	split($0, fields, "\t")
	if (fields[2] != "script") {
		print $0
		next
	}
	if (!(fields[1] in key_scripts)) {
		key_order[++key_count] = fields[1]
	}
	separator = index(fields[3], ":")
	key_scripts[fields[1]] = key_scripts[fields[1]] "\002" substr(fields[3], 1, separator - 1) "\003" substr(fields[3], separator + 1)
	next
}

END {
	for (current_key_index = 1; current_key_index <= key_count; current_key_index++) {
		infer(key_order[current_key_index], key_scripts[key_order[current_key_index]])
	}
}

# ---------------------------------------------------------------------------
# Paths.

function base_name(path,   slash) {
	slash = last_slash(path)
	return slash ? substr(path, slash + 1) : path
}

function dir_name(path,   slash) {
	slash = last_slash(path)
	return slash ? substr(path, 1, slash - 1) : "."
}

function last_slash(path,   position) {
	for (position = length(path); position > 0; position--) {
		if (substr(path, position, 1) == "/") {
			return position
		}
	}
	return 0
}

function has_segment(path, name,   segments, count, index_) {
	count = split(path, segments, "/")
	for (index_ = 1; index_ <= count; index_++) {
		if (segments[index_] == name) {
			return 1
		}
	}
	return 0
}

# clean_path resolves "." and ".." segments: "." for the root, "" for a
# path that climbs above it.
function clean_path(path,   segments, count, index_, kept, depth, result) {
	count = split(path, segments, "/")
	depth = 0
	for (index_ = 1; index_ <= count; index_++) {
		if (segments[index_] == "" || segments[index_] == ".") {
			continue
		}
		if (segments[index_] == "..") {
			if (depth == 0) {
				return ""
			}
			depth--
			continue
		}
		depth++
		kept[depth] = segments[index_]
	}
	if (depth == 0) {
		return "."
	}
	result = kept[1]
	for (index_ = 2; index_ <= depth; index_++) {
		result = result "/" kept[index_]
	}
	return result
}

# resolve answers the repository path a word names from the directory a
# command runs in: "." for the root, "?" when the directory or the word is
# computed, "" for a path outside the repository.
function resolve(directory, word) {
	if (substr(word, 1, length(root_marker)) == root_marker) {
		word = substr(word, length(root_marker) + 1)
		if (word ~ /[$`]/) {
			return "?"
		}
		return clean_path(word)
	}
	if (word ~ /[$`]/) {
		return "?"
	}
	if (substr(word, 1, 1) == "/" || substr(word, 1, 1) == "~") {
		return ""
	}
	if (directory == "?") {
		return "?"
	}
	sub(/\/\.\.\.$/, "", word)
	if (word == "...") {
		word = "."
	}
	return clean_path(directory == "." ? word : directory "/" word)
}

# ---------------------------------------------------------------------------
# What a stage reads.

function emit(key, line) {
	if ((key SUBSEP line) in emitted) {
		return
	}
	emitted[key SUBSEP line] = 1
	print key "\t" line
	emitted_count[key]++
}

# run_everything records the first reason the stage's inputs cannot be
# narrowed; one is enough.
function run_everything(key, reason) {
	if (key in everything_reason) {
		return
	}
	gsub(/[\t\n\r]/, " ", reason)
	everything_reason[key] = reason
}

function add_why(key, text) {
	if ((key SUBSEP "why" SUBSEP text) in why_seen) {
		return
	}
	why_seen[key SUBSEP "why" SUBSEP text] = 1
	why_count[key]++
	if (why_count[key] <= maximum_why) {
		why_text[key] = why_text[key] (why_text[key] == "" ? "" : ", ") text
	}
}

# input_directory makes a directory an input: every change under it.
function input_directory(key, directory, command) {
	if (directory == "?") {
		run_everything(key, "it runs " command " after changing to a directory the script computes")
		return
	}
	if (directory == "." || directory == "") {
		run_everything(key, "it runs " command " in the repository root, which names no narrower input")
		return
	}
	emit(key, "prefix\tdir:" directory)
	add_why(key, directory "/")
}

function input_go(key, directory, command) {
	input_directory(key, directory, command)
	if (directory == "?" || directory == "." || directory == "") {
		return
	}
	if (go_module_of(directory) != "" && (directory in has_go_below)) {
		emit(key, "go\tdir:" directory "/...")
	}
}

function input_pnpm(key, directory, command,   project) {
	input_directory(key, directory, command)
	if (directory == "?" || directory == "." || directory == "") {
		return
	}
	project = directory
	while (project != "." && !(project in is_pnpm_project)) {
		project = dir_name(project)
	}
	if (project != ".") {
		emit(key, "pnpm\tdir:" project)
		read_package_scripts(key, project)
	}
}

# read_package_scripts reads every script a package.json declares, each as a
# command line run in the project's directory: the package manager runs
# them, and they may read files outside it (a schema the build generates
# types from, a shared configuration).
function read_package_scripts(key, project,   manifest, line, in_scripts, name, value, saved_depth, read_status) {
	if ((key SUBSEP "scripts" SUBSEP project) in unit_seen) {
		return
	}
	unit_seen[key SUBSEP "scripts" SUBSEP project] = 1
	manifest = project "/package.json"
	in_scripts = 0
	saved_depth = shell_depth
	while ((read_status = (getline line < manifest)) > 0) {
		if (!in_scripts) {
			if (line ~ /"scripts"[ \t]*:[ \t]*\{/) {
				in_scripts = 1
				sub(/^.*"scripts"[ \t]*:[ \t]*\{/, "", line)
			} else {
				continue
			}
		}
		while (match(line, /"([^"\\]|\\.)*"[ \t]*:[ \t]*"([^"\\]|\\.)*"/)) {
			value = substr(line, RSTART, RLENGTH)
			line = substr(line, RSTART + RLENGTH)
			sub(/^"([^"\\]|\\.)*"[ \t]*:[ \t]*"/, "", value)
			sub(/"$/, "", value)
			gsub(/\\"/, "\"", value)
			gsub(/\\\\/, "\\", value)
			scan_line(key, value, project, 1)
		}
		if (line ~ /\}/) {
			break
		}
	}
	close(manifest)
	if (read_status < 0) {
		run_everything(key, manifest " could not be read")
	}
	shell_depth = saved_depth
}

function go_module_of(directory) {
	while (1) {
		if (directory in is_go_module) {
			return directory
		}
		if (directory == "." || directory == "") {
			return ""
		}
		directory = dir_name(directory)
	}
}

# input_path makes a tracked file or directory an input, and answers
# whether the word named one.
function input_path(key, path) {
	if (path == "" || path == "?" || path == ".") {
		return 0
	}
	if (path in tracked) {
		emit(key, "file\t" path)
		add_why(key, path)
		return 1
	}
	if (path in tracked_directory) {
		emit(key, "prefix\tdir:" path)
		add_why(key, path "/")
		return 1
	}
	return 0
}

# ---------------------------------------------------------------------------
# The work list: the stage's own script, then every Makefile target and
# repository script it reaches, each read once.

function infer(key, scripts,   unit, entries, entry_count, entry_index, separator, data_index, working_directory) {
	unit_count = 0
	split("", unit_kind)
	split("", unit_argument)
	split("", unit_second)
	split("", unit_directory)
	split("", unit_depth)
	split("", unit_overrides)
	split("", unit_seen)
	current_key = key
	entry_count = split(scripts, entries, "\002")
	for (entry_index = 1; entry_index <= entry_count; entry_index++) {
		if (entries[entry_index] == "") {
			continue
		}
		separator = index(entries[entry_index], "\003")
		data_index = substr(entries[entry_index], 1, separator - 1)
		working_directory = substr(entries[entry_index], separator + 1)
		start_directory = working_directory == "" ? "." : clean_path(working_directory)
		if (start_directory == "") {
			start_directory = "?"
		}
		enqueue("inline", data "/script." data_index, "", start_directory, 0, "")
	}
	for (unit = 1; unit <= unit_count; unit++) {
		if (unit > maximum_units) {
			run_everything(key, "its scripts and Makefile targets reach more than " maximum_units " units to read")
			break
		}
		if (unit_kind[unit] == "make") {
			read_make_target(key, unit)
		} else {
			read_shell_file(key, unit)
		}
	}
	if (key in everything_reason) {
		emit(key, "all\t" everything_reason[key])
	} else if (emitted_count[key] == 0) {
		emit(key, "all\tits script reads no file of the repository this analysis can see")
	}
	if (why_text[key] != "") {
		emit(key, "why\t" why_text[key] (why_count[key] > maximum_why ? " and " (why_count[key] - maximum_why) " more" : ""))
	}
}

function enqueue(kind, argument, second, directory, depth, overrides,   identity) {
	identity = kind SUBSEP argument SUBSEP second SUBSEP directory SUBSEP overrides
	if (identity in unit_seen) {
		return
	}
	if (depth > maximum_depth) {
		run_everything(current_key, "its scripts call each other more than " maximum_depth " levels deep")
		return
	}
	unit_seen[identity] = 1
	unit_count++
	unit_kind[unit_count] = kind
	unit_argument[unit_count] = argument
	unit_second[unit_count] = second
	unit_directory[unit_count] = directory
	unit_depth[unit_count] = depth
	unit_overrides[unit_count] = overrides
}

# ---------------------------------------------------------------------------
# Shell.

# read_shell_file reads one script - the stage's own, or a repository
# script it runs - joining continued lines and leaving out here-document
# bodies, which are data.
function read_shell_file(key, unit,   script_path) {
	script_path = unit_kind[unit] == "script" ? unit_argument[unit] : ""
	start_shell(unit_directory[unit], script_path)
	shell_depth = unit_depth[unit]
	read_shell_lines(key, unit_argument[unit], unit_directory[unit], script_path == "" ? "the script of the stage" : "the script " script_path)
}

# start_shell forgets what the previous shell defined.
function start_shell(directory, script_path) {
	split("", shell_variable)
	split("", shell_function)
	split("", function_runs_arguments)
	split("", function_changes_directory)
	split("", sourced_directory)
	has_external_functions = 0
	case_depth = 0
	open_lines = 0
	source_depth = 0
	shell_start_directory = directory
	shell_script_path = script_path
}

# read_shell_lines reads every line of a script whose shell starts in
# directory, and answers the directory the shell ends in. The body of a
# function moves the shell where the function is called, not where it is
# defined, so it is read from the directory of the definition and that
# directory is what the line after it runs in.
function read_shell_lines(key, path, directory, description,   line, logical, heredoc_end, read_status, body, indentation, function_directory, in_function, is_moved) {
	find_functions(path)
	logical = ""
	heredoc_end = ""
	in_function = 0
	while ((read_status = (getline line < path)) > 0) {
		sub(/\r$/, "", line)
		if (heredoc_end != "") {
			if (trim_tabs(line) == heredoc_end) {
				heredoc_end = ""
			}
			continue
		}
		if (line ~ /\\$/) {
			logical = logical substr(line, 1, length(line) - 1) " "
			continue
		}
		logical = logical line
		if (is_open(logical) && open_lines < 400) {
			logical = logical "\n"
			open_lines++
			continue
		}
		open_lines = 0
		heredoc_end = heredoc_delimiter(logical)
		if (in_function) {
			function_directory = scan_line(key, logical, function_directory, 0)
			if (function_directory != directory) {
				is_moved = 1
			}
			if (substr(logical, 1, length(indentation) + 1) == indentation "}") {
				in_function = 0
			}
		} else if (function_definition(logical) != "") {
			body = substr(logical, definition_length + 1)
			function_directory = scan_line(key, logical, directory, 0)
			is_moved = function_directory != directory
			if (!is_whole_body(body)) {
				if (is_moved && index(body, "}") > 0) {
					run_everything(key, "the end of a function that changes directory could not be found in " description)
				}
				in_function = 1
				match(logical, /^[ \t]*/)
				indentation = substr(logical, 1, RLENGTH)
			}
		} else {
			directory = scan_line(key, logical, directory, 0)
		}
		logical = ""
	}
	if (logical != "") {
		directory = scan_line(key, logical, directory, 0)
	}
	close(path)
	if (read_status < 0) {
		run_everything(key, description " could not be read")
	}
	if (in_function && is_moved) {
		run_everything(key, "the end of a function that changes directory could not be found in " description)
	}
	return directory
}

# function_definition answers the name of the function a line starts to
# define, "" when it defines none, and leaves the length of the text up to
# the body in definition_length.
function function_definition(line,   name) {
	if (!match(line, /^[ \t]*(function[ \t]+)?[A-Za-z_][A-Za-z0-9_.:-]*[ \t]*\(\)/) && !match(line, /^[ \t]*function[ \t]+[A-Za-z_][A-Za-z0-9_.:-]*/)) {
		return ""
	}
	definition_length = RLENGTH
	name = substr(line, 1, RLENGTH)
	sub(/^[ \t]*(function[ \t]+)?/, "", name)
	sub(/[ \t]*\(\)$/, "", name)
	return name
}

# is_whole_body reports whether the text after a function's name holds its
# whole body: a subshell, which is read as one line, or braces that close.
function is_whole_body(body) {
	return body ~ /^[ \t]*\(/ || body ~ /^[ \t]*\{.*[; \t]\}[ \t;]*(#.*)?$/
}

# is_open reports whether a line ends inside a quote or a parenthesis, so the
# next line continues it: a multi-line $( ), array or quoted string.
function is_open(text,   position, length_, character, quote, depth) {
	quote = 0
	depth = 0
	length_ = length(text)
	for (position = 1; position <= length_; position++) {
		character = substr(text, position, 1)
		if (quote == 1) {
			if (character == "'") {
				quote = 0
			}
			continue
		}
		if (character == "\\") {
			position++
			continue
		}
		if (quote == 2) {
			if (character == "\"") {
				quote = 0
			} else if (character == "$" && substr(text, position + 1, 1) == "(") {
				depth++
				position++
			} else if (character == ")" && depth > 0) {
				depth--
			}
			continue
		}
		if (character == "#" && (position == 1 || substr(text, position - 1, 1) ~ /[ \t]/)) {
			break
		}
		if (character == "'") {
			quote = 1
		} else if (character == "\"") {
			quote = 2
		} else if (character == "(") {
			depth++
		} else if (character == ")" && depth > 0) {
			depth--
		}
	}
	return quote != 0 || depth > 0
}

function trim_tabs(text) {
	sub(/^[ \t]+/, "", text)
	sub(/[ \t]+$/, "", text)
	return text
}

# source_file reads a script sourced into the shell that reads it: its
# functions and variables become the caller's, so it is read at once rather
# than queued, and so does the directory it ends in, which it answers.
function source_file(key, path, directory,   identity, saved_script_path, saved_case_depth, saved_open_lines) {
	identity = path SUBSEP directory
	if (identity in sourced_directory) {
		return sourced_directory[identity]
	}
	if (source_depth >= maximum_depth) {
		run_everything(key, "its scripts source each other more than " maximum_depth " levels deep")
		return "?"
	}
	# A script that sources itself again, behind an include guard, moves
	# nothing the second time.
	sourced_directory[identity] = directory
	source_depth++
	saved_script_path = shell_script_path
	saved_case_depth = case_depth
	saved_open_lines = open_lines
	shell_script_path = path
	case_depth = 0
	open_lines = 0
	sourced_directory[identity] = read_shell_lines(key, path, directory, "the script " path)
	shell_script_path = saved_script_path
	case_depth = saved_case_depth
	open_lines = saved_open_lines
	source_depth--
	return sourced_directory[identity]
}

# find_functions records the functions a script defines before any line of
# it is read, so a call above the definition is known, and marks those whose
# body runs its arguments ("$@") and those that may leave the shell in
# another directory.
function find_functions(path,   line, name, other, current, is_subshell, bodies, is_changed) {
	current = ""
	while ((getline line < path) > 0) {
		sub(/\r$/, "", line)
		name = function_definition(line)
		if (name != "") {
			shell_function[name] = 1
			current = name
			line = substr(line, definition_length + 1)
			is_subshell = line ~ /^[ \t]*\(/
		}
		if (current != "" && line ~ /(^|[;&|({][ \t]*|(then|do|if|else|!)[ \t]+|^[ \t]+)"?\$(\{@\}|@|\*)"?([ \t;]|$)/) {
			function_runs_arguments[current] = 1
		}
		if (current != "" && !is_subshell) {
			bodies[current] = bodies[current] "\n" line
			if (line ~ /(^|[ \t;&|{])(cd|pushd|popd)([ \t;&|]|$)/) {
				function_changes_directory[current] = 1
			}
		}
		if (line ~ /^\}/ || (name != "" && is_whole_body(line))) {
			current = ""
		}
	}
	close(path)
	# A function that calls one that changes directory changes it too.
	do {
		is_changed = 0
		for (name in bodies) {
			if (name in function_changes_directory) {
				continue
			}
			for (other in function_changes_directory) {
				if (bodies[name] ~ ("(^|[^A-Za-z0-9_.:-])" other "([^A-Za-z0-9_.:-]|$)")) {
					function_changes_directory[name] = 1
					is_changed = 1
					break
				}
			}
		}
	} while (is_changed)
}

# heredoc_delimiter answers the word that ends a here-document the line
# opens, or "".
function heredoc_delimiter(line,   position, rest) {
	position = index(line, "<<")
	while (position > 0) {
		rest = substr(line, position + 2)
		if (substr(rest, 1, 1) == "<") {
			line = substr(rest, 2)
			position = index(line, "<<")
			continue
		}
		sub(/^-/, "", rest)
		sub(/^[ \t]*/, "", rest)
		gsub(/["']/, "", rest)
		if (match(rest, /^[A-Za-z_][A-Za-z0-9_]*/)) {
			return substr(rest, 1, RLENGTH)
		}
		return ""
	}
	return ""
}

# substitute_variables replaces $NAME and ${NAME} with the literal value a
# variable of this script was assigned, and the "directory of this script"
# idioms with that directory.
function substitute_variables(line,   name, script_directory_value, replaced, reference, fallback) {
	if (shell_script_path != "") {
		script_directory_value = root_marker dir_name(shell_script_path)
	} else {
		script_directory_value = shell_start_directory == "?" ? "?" : root_marker shell_start_directory
	}
	replaced = line
	gsub(/\$\(cd "\$\(dirname "(\$0|\$\{BASH_SOURCE\[0\]\}|\$BASH_SOURCE)"\)" *&& *pwd( -P)?\)/, script_directory_value, replaced)
	gsub(/\$\(cd "\$\(dirname "(\$0|\$\{BASH_SOURCE\[0\]\}|\$BASH_SOURCE)"\)\/\.\." *&& *pwd( -P)?\)/, script_directory_value "/..", replaced)
	gsub(/\$\(dirname "?(\$0|\$\{BASH_SOURCE\[0\]\}|\$BASH_SOURCE)"?\)/, script_directory_value, replaced)
	if (line_directory != "?") {
		gsub(/\$\(pwd( -P)?\)/, root_marker line_directory, replaced)
		gsub(/\$\{PWD\}|\$PWD/, root_marker line_directory, replaced)
	}
	while (match(replaced, /\$\{[A-Za-z_][A-Za-z0-9_]*:?-[^}$`"]*\}/)) {
		reference = substr(replaced, RSTART + 2, RLENGTH - 3)
		name = reference
		sub(/:?-.*$/, "", name)
		fallback = reference
		sub(/^[A-Za-z_][A-Za-z0-9_]*:?-/, "", fallback)
		replaced = substr(replaced, 1, RSTART - 1) ((name in shell_variable) ? shell_variable[name] : fallback) substr(replaced, RSTART + RLENGTH)
	}
	for (name in shell_variable) {
		replaced = replace_all(replaced, "${" name "}", shell_variable[name])
		while (match(replaced, "\\$" name "([^A-Za-z0-9_]|$)")) {
			replaced = substr(replaced, 1, RSTART - 1) shell_variable[name] substr(replaced, RSTART + 1 + length(name))
		}
	}
	return replaced
}

# replace_all replaces every occurrence of a literal text.
function replace_all(text, literal, replacement,   position, result) {
	result = ""
	while ((position = index(text, literal)) > 0) {
		result = result substr(text, 1, position - 1) replacement
		text = substr(text, position + length(literal))
	}
	return result text
}

# record_assignment remembers NAME=value when the value is a literal, so a
# later "$NAME" resolves.
function record_assignment(line,   text, name, value) {
	text = line
	sub(/^[ \t]*(local|export|readonly|declare)[ \t]+/, "", text)
	if (!match(text, /^[A-Za-z_][A-Za-z0-9_]*=/) || text ~ /^[A-Za-z_][A-Za-z0-9_]*=\(/) {
		return
	}
	name = substr(text, 1, RLENGTH - 1)
	value = substr(text, RLENGTH + 1)
	sub(/[ \t]*(#.*)?$/, "", value)
	if (value ~ /^"?\$\(mktemp[^)]*\)"?$/) {
		shell_variable[name] = "/ankra-temporary-" name
		return
	}
	if (value ~ /^"[^"]*"$/ || value ~ /^'[^']*'$/) {
		value = substr(value, 2, length(value) - 2)
	}
	if (value ~ /[$`"' \t;|&()<>]/ || value == "") {
		delete shell_variable[name]
		return
	}
	shell_variable[name] = value
}

# scan_line splits one logical line into simple commands and reads each,
# answering the directory the next line runs in. In a make recipe
# (is_recipe) every line is its own shell, so its cd does not carry over.
function scan_line(key, line, directory, is_recipe,   is_pattern, function_name, length_, position, character, quote, segment, depth, frame_segment, frame_kind, frame_directory, frame_quote, next_character, paren_depth, brace_depth) {
	function_name = function_definition(line)
	if (function_name != "") {
		shell_function[function_name] = 1
		line = substr(line, definition_length + 1)
	}
	if (case_depth > 0 && match(line, /^[ \t]*\(?[^()]*\)/) && substr(line, RSTART, RLENGTH) !~ /\$$/) {
		line = substr(line, RSTART + RLENGTH)
	}
	if (line ~ /(^|[ \t;&|])case[ \t]/) {
		case_depth++
	}
	if (line ~ /(^|[ \t;&|])esac([ \t;&|)]|$)/ && case_depth > 0) {
		case_depth--
	}
	line_directory = directory
	line = substitute_variables(line)
	record_assignment(line)

	quote = 0
	segment = ""
	depth = 0
	is_pattern = 0
	if (line ~ /(^|[ \t;&|])case[ \t].*[ \t]in[ \t]*$/) {
		sub(/[ \t]in[ \t]*$/, " in ", line)
	}
	length_ = length(line)
	for (position = 1; position <= length_; position++) {
		character = substr(line, position, 1)
		next_character = substr(line, position + 1, 1)
		if (quote == 1) {
			segment = segment character
			if (character == "'") {
				quote = 0
			}
			continue
		}
		if (character == "\\") {
			segment = segment character next_character
			position++
			continue
		}
		if (character == "$" && next_character == "(" && substr(line, position + 2, 1) == "(") {
			# Arithmetic is data: it stands for a number.
			paren_depth = 0
			segment = segment "$_"
			for (; position <= length_; position++) {
				character = substr(line, position, 1)
				if (character == "(") {
					paren_depth++
				} else if (character == ")") {
					paren_depth--
					if (paren_depth == 0) {
						break
					}
				}
			}
			continue
		}
		if (character == "$" && next_character == "{") {
			brace_depth = 0
			for (; position <= length_; position++) {
				character = substr(line, position, 1)
				segment = segment (character == " " || character == "\t" ? "_" : character)
				if (character == "{") {
					brace_depth++
				} else if (character == "}") {
					brace_depth--
					if (brace_depth == 0) {
						break
					}
				}
			}
			continue
		}
		if ((character == "$" && next_character == "(") || character == "`") {
			if (character == "`" && depth > 0 && frame_kind[depth] == "tick") {
				directory = command_segment(key, segment, directory)
				segment = frame_segment[depth] "$_"
				directory = frame_directory[depth]
				quote = frame_quote[depth]
				depth--
				continue
			}
			depth++
			frame_segment[depth] = segment
			segment = ""
			frame_kind[depth] = character == "`" ? "tick" : "substitution"
			frame_directory[depth] = directory
			frame_quote[depth] = quote
			quote = 0
			if (character == "$") {
				position++
			}
			continue
		}
		if (quote == 2) {
			if (character == "\"") {
				quote = 0
			}
			segment = segment character
			continue
		}
		if (segment ~ /(^|[ \t])\[\[([ \t]|$)/ && segment !~ /(^|[ \t])\]\]([ \t]|$)/) {
			# Inside [[ ]] every character is an operand: a regular
			# expression's ( | ) separate nothing.
			segment = segment character
			continue
		}
		if (character == "'") {
			quote = 1
			segment = segment character
			continue
		}
		if (character == "\"") {
			quote = 2
			segment = segment character
			continue
		}
		if (character == "#" && (segment == "" || segment ~ /[ \t]$/)) {
			break
		}
		if (character == "&" && (next_character == ">" || segment ~ /[<>]$/)) {
			segment = segment character
			continue
		}
		if (character == "(" && segment ~ /[A-Za-z_][A-Za-z0-9_]*(\[[^]]*\])?\+?=$/) {
			# An array literal is data: its words run nothing.
			paren_depth = 0
			for (; position <= length_; position++) {
				character = substr(line, position, 1)
				if (character == "(") {
					paren_depth++
				} else if (character == ")") {
					paren_depth--
					if (paren_depth == 0) {
						break
					}
				}
			}
			segment = segment "$_"
			continue
		}
		if (character == "(" && next_character == "(" && segment ~ /^[ \t]*((if|while|until|elif|then|do|else|!)[ \t]+)*$/) {
			# An arithmetic command, (( ... )), runs nothing.
			paren_depth = 0
			for (; position <= length_; position++) {
				character = substr(line, position, 1)
				if (character == "(") {
					paren_depth++
				} else if (character == ")") {
					paren_depth--
					if (paren_depth == 0) {
						break
					}
				}
			}
			continue
		}
		if (is_pattern && character == "|") {
			segment = ""
			continue
		}
		if (character == ";" && (next_character == ";" || next_character == "&")) {
			directory = command_segment(key, segment, directory)
			segment = ""
			position++
			is_pattern = 1
			continue
		}
		if (character == ";" || character == "&" || character == "|" || character == "\n") {
			directory = command_segment(key, segment, directory)
			segment = ""
			continue
		}
		if ((character == " " || character == "\t") && segment ~ /(^|[ \t])case[ \t]+[^ \t]+[ \t]+in$/) {
			directory = command_segment(key, segment, directory)
			segment = ""
			is_pattern = 1
			continue
		}
		if (character == "(") {
			directory = command_segment(key, segment, directory)
			segment = ""
			depth++
			frame_segment[depth] = ""
			frame_kind[depth] = "subshell"
			frame_directory[depth] = directory
			frame_quote[depth] = 0
			continue
		}
		if (character == ")" && is_pattern && depth == 0) {
			segment = ""
			is_pattern = 0
			continue
		}
		if (character == ")") {
			if (depth == 0) {
				# A case pattern: "pattern)" names no command.
				segment = ""
				continue
			}
			directory = command_segment(key, segment, directory)
			segment = frame_kind[depth] == "substitution" ? frame_segment[depth] "$_" : ""
			directory = frame_directory[depth]
			quote = frame_quote[depth]
			depth--
			continue
		}
		segment = segment character
	}
	directory = command_segment(key, segment, directory)
	while (depth > 0) {
		directory = frame_directory[depth]
		depth--
	}
	if (is_recipe) {
		return ""
	}
	return directory
}

# words splits a simple command into words, quotes removed. A
# single-quoted "$" is literal text, so it is kept as a character the
# variable checks do not read.
function split_words(segment, words,   count, position, character, quote, word, has_word, length_) {
	count = 0
	word = ""
	has_word = 0
	quote = 0
	length_ = length(segment)
	for (position = 1; position <= length_; position++) {
		character = substr(segment, position, 1)
		if (quote == 1) {
			if (character == "'") {
				quote = 0
			} else {
				word = word (character == "$" ? "\001" : character)
			}
			continue
		}
		if (quote == 2) {
			if (character == "\"") {
				quote = 0
			} else if (character == "\\") {
				position++
				word = word substr(segment, position, 1)
			} else {
				word = word character
			}
			continue
		}
		if (character == "'") {
			quote = 1
			has_word = 1
			continue
		}
		if (character == "\"") {
			quote = 2
			has_word = 1
			continue
		}
		if (character == "\\") {
			position++
			word = word substr(segment, position, 1)
			has_word = 1
			continue
		}
		if (character == " " || character == "\t") {
			if (has_word) {
				words[++count] = word
			}
			word = ""
			has_word = 0
			continue
		}
		word = word character
		has_word = 1
	}
	if (has_word) {
		words[++count] = word
	}
	return count
}

# command_segment reads one simple command run in directory, and answers
# the directory the next command runs in.
function command_segment(key, segment, directory,   words, count, first, command, index_, target, word) {
	split("", words)
	count = split_words(segment, words)
	first = 1
	while (first <= count) {
		word = words[first]
		if (word ~ /^[A-Za-z_][A-Za-z0-9_]*(\[[^]]*\])?\+?=/ || (word in is_keyword)) {
			if (word == "for" || word == "case" || word == "select" || word == "in") {
				return directory
			}
			first++
			continue
		}
		if (word == "env" || word == "exec" || word == "nohup" || word == "sudo" || word == "builtin" || word == "time" || word == "xargs") {
			first++
			while (first <= count && substr(words[first], 1, 1) == "-") {
				first++
			}
			continue
		}
		if (word == "nice" || word == "timeout") {
			first++
			while (first <= count && (substr(words[first], 1, 1) == "-" || words[first] ~ /^[0-9.]+[smhd]?$/)) {
				first++
			}
			continue
		}
		if (word == "command" && first < count) {
			if (words[first + 1] == "-v" || words[first + 1] == "-V") {
				return directory
			}
			first++
			continue
		}
		break
	}
	if (first > count) {
		return directory
	}
	count = drop_redirections(key, words, first, count, directory)
	if (first > count) {
		return directory
	}
	command = words[first]

	if (command == "cd" || command == "pushd") {
		if (first + 1 > count) {
			return "?"
		}
		target = words[first + 1]
		if (target == "-" || target == "--") {
			target = words[first + 2]
		}
		if (target == "") {
			return "?"
		}
		target = resolve(directory, target)
		return target == "" ? "?" : target
	}
	if (command == "popd") {
		return shell_start_directory
	}
	if (command == "$@" || command == "${@}" || command == "$*") {
		return directory
	}
	if (command in shell_function) {
		if (command in function_runs_arguments) {
			target = ""
			for (index_ = first + 1; index_ <= count; index_++) {
				target = target " " shell_quote(words[index_])
			}
			if (command in function_changes_directory) {
				command_segment(key, target, "?")
				return "?"
			}
			return command_segment(key, target, directory)
		}
		return (command in function_changes_directory) ? "?" : directory
	}
	if (command ~ /[$`]/ && substr(command, 1, length(root_marker)) != root_marker) {
		run_everything(key, "it runs a command named by a variable (" command ")")
		return directory
	}
	if (command == "eval") {
		run_everything(key, "it runs eval, whose command is computed")
		return directory
	}
	if (command == "make" || command == "gmake") {
		read_make_command(key, words, first, count, directory)
		return directory
	}
	if (command == "bash" || command == "sh" || command == "dash" || command == "zsh" || command == "ksh" || command == "source" || command == ".") {
		return read_script_command(key, words, first, count, directory, command)
	}
	if (command == "go") {
		read_go_command(key, words, first, count, directory)
		return directory
	}
	if (command == "gofmt" || command == "goimports" || command == "golangci-lint" || command == "staticcheck" || command == "govulncheck") {
		read_go_tool(key, words, first, count, directory, command)
		return directory
	}
	if (command == "cargo") {
		read_cargo_command(key, words, first, count, directory)
		return directory
	}
	if (command == "pnpm" || command == "npm" || command == "yarn") {
		read_package_manager(key, words, first, count, directory, command)
		return directory
	}
	if (command == "corepack") {
		if (words[first + 1] == "pnpm" || words[first + 1] == "npm" || words[first + 1] == "yarn") {
			read_package_manager(key, words, first + 1, count, directory, words[first + 1])
		}
		return directory
	}
	if (command in is_interpreter) {
		read_interpreter(key, words, first, count, directory, command)
		return directory
	}
	if (command in is_inert) {
		for (index_ = first + 1; index_ <= count; index_++) {
			input_word(key, directory, words[index_])
		}
		return directory
	}
	if (index(command, "/") > 0 || substr(command, 1, length(root_marker)) == root_marker) {
		target = resolve(directory, command)
		if (target != "" && target != "?" && (target in tracked)) {
			input_path(key, target)
			enqueue("script", target, "", directory, shell_depth + 1, "")
			return directory
		}
		if ((target != "" && target != "?") || substr(command, 1, 17) == "/ankra-temporary-") {
			# A program the stage built - an untracked path of the
			# workspace or a temporary file - was built from inputs read
			# where it was built; it reads what its command line names.
			read_named_only(key, words, first, count, directory, command)
			return directory
		}
		read_file_tool(key, words, first, count, directory, command)
		return directory
	}
	if (command in is_project_tool) {
		read_project_tool(key, words, first, count, directory, command)
		return directory
	}
	if (has_external_functions && command ~ /^[a-z][a-z0-9]*(_[a-z0-9]+)+$/) {
		# A snake_case name after a script outside the repository was
		# sourced is one of its functions, which read what they are given.
		for (index_ = first + 1; index_ <= count; index_++) {
			input_word(key, directory, words[index_])
		}
		return directory
	}
	read_file_tool(key, words, first, count, directory, command)
	return directory
}

function shell_quote(word) {
	gsub(/'/, "", word)
	return "'" word "'"
}

# drop_redirections removes redirection words, keeping an input file
# redirected from as an input, and answers the new word count.
function drop_redirections(key, words, first, count,   directory, index_, kept, word, operator) {
	kept = first - 1
	for (index_ = first; index_ <= count; index_++) {
		word = words[index_]
		if (match(word, /^[0-9]*(<<<|<<-?|<>|<&|>&|>>|<|>|&>)/)) {
			operator = substr(word, RSTART, RLENGTH)
			word = substr(word, RLENGTH + 1)
			if (word == "" && operator !~ /&$/) {
				index_++
				word = words[index_]
			}
			if (operator ~ /^[0-9]*<$/) {
				input_word(key, directory, word)
			}
			continue
		}
		words[++kept] = words[index_]
	}
	return kept
}

# input_word makes a word an input when it names a tracked file or
# directory, and answers 1 for one, -1 for a computed path, 2 for a path
# outside the repository and 0 for anything else. Flags are read for the
# value after "=".
function input_word(key, directory, word,   path) {
	if (word == "" || word == "-" || word == "--") {
		return 0
	}
	if (word ~ /^\$_/ || word == "$@" || word == "$*") {
		return -1
	}
	if (substr(word, 1, 1) == "-") {
		if (index(word, "=") == 0) {
			return 0
		}
		word = substr(word, index(word, "=") + 1)
	}
	sub(/^(dir|file|path):/, "", word)
	if (word ~ /[*?\[]/) {
		return input_glob_parent(key, directory, word)
	}
	if (directory == "?" && may_name_tracked(word)) {
		run_everything(key, "it names " word " after changing to a directory the script computes")
		return -1
	}
	path = resolve(directory, word)
	if (path == "?") {
		return index(word, "/") > 0 || substr(word, 1, length(root_marker)) == root_marker ? -1 : 0
	}
	if (path == "") {
		return 2
	}
	return input_path(key, path)
}

# input_glob_parent makes the directory above a glob an input.
function input_glob_parent(key, directory, word,   stem, path) {
	stem = word
	sub(/[^\/]*[*?\[].*$/, "", stem)
	sub(/\/$/, "", stem)
	if (stem == "") {
		return 0
	}
	if (directory == "?" && may_name_tracked(stem)) {
		run_everything(key, "it names " word " after changing to a directory the script computes")
		return -1
	}
	path = resolve(directory, stem)
	return input_path(key, path)
}

# may_name_tracked reports whether a relative word names a tracked file or
# directory from any directory of the repository: what a word can mean in a
# directory the program does not know.
function may_name_tracked(word,   path, ending) {
	if (word ~ /[$`]/ || word ~ /^[\/~]/ || substr(word, 1, length(root_marker)) == root_marker) {
		return 0
	}
	if (!has_tracked_endings) {
		has_tracked_endings = 1
		for (path in tracked) {
			for (ending = path; ending != ""; ending = index(ending, "/") > 0 ? substr(ending, index(ending, "/") + 1) : "") {
				tracked_ending[ending] = 1
			}
		}
		for (path in tracked_directory) {
			for (ending = path; ending != ""; ending = index(ending, "/") > 0 ? substr(ending, index(ending, "/") + 1) : "") {
				tracked_ending[ending] = 1
			}
		}
	}
	while (word ~ /^\.\.?\//) {
		sub(/^\.\.?\/+/, "", word)
	}
	word = clean_path(word)
	return word == "." || word == ".." || word == "" || (word in tracked_ending)
}

# read_file_tool reads a command that reads the files named on its command
# line, or its whole working directory when it names none.
function read_file_tool(key, words, first, count, directory, command,   index_, named, word, path, answer) {
	named = 0
	for (index_ = first + 1; index_ <= count; index_++) {
		word = words[index_]
		sub(/^(dir|file|path):/, "", word)
		if (word == "." || word == "./" || word == "./...") {
			input_directory(key, directory, command)
			return
		}
		answer = input_word(key, directory, words[index_])
		if (answer == -1) {
			input_directory(key, "?", command)
			return
		}
		if (answer != 0) {
			named = 1
		}
	}
	if (!named) {
		input_directory(key, directory, command)
	}
}

# read_named_only reads a command that reads only what its command line
# names: "." is the whole working directory, a computed path anything.
function read_named_only(key, words, first, count, directory, command,   index_, word, answer) {
	for (index_ = first + 1; index_ <= count; index_++) {
		word = words[index_]
		sub(/^(dir|file|path):/, "", word)
		if (word == "." || word == "./" || word == "./...") {
			input_directory(key, directory, command)
			return
		}
		answer = input_word(key, directory, words[index_])
		if (answer == -1) {
			input_directory(key, "?", command)
			return
		}
	}
}

# read_project_tool reads a build or test tool: it reads its whole working
# directory unless a path written as one (./x, x/y) narrows it.
function read_project_tool(key, words, first, count, directory, command,   index_, named, word, path) {
	named = 0
	for (index_ = first + 1; index_ <= count; index_++) {
		word = words[index_]
		if (substr(word, 1, 1) == "-" || index(word, "=") > 0) {
			continue
		}
		if (substr(word, 1, 2) == "./" || substr(word, 1, 3) == "../" || index(word, "/") > 0) {
			path = resolve(directory, word)
			if (path == "." || path == "?") {
				input_directory(key, path, command)
				return
			}
			if (input_path(key, path)) {
				named = 1
			}
		}
	}
	if (!named) {
		input_directory(key, directory, command)
	}
}

function read_interpreter(key, words, first, count, directory, command,   index_, word, path, has_script) {
	has_script = 0
	for (index_ = first + 1; index_ <= count; index_++) {
		word = words[index_]
		if (word == "-m") {
			read_project_tool(key, words, index_, count, directory, command " -m " words[index_ + 1])
			return
		}
		if (word == "-e" || word == "-c" || word == "--eval" || word == "-p") {
			input_directory(key, directory, command " " word)
			return
		}
		if (substr(word, 1, 1) == "-") {
			continue
		}
		path = resolve(directory, word)
		if (!has_script) {
			if (path == "" || path == "?" || !(path in tracked)) {
				input_directory(key, directory, command " " word)
				return
			}
			has_script = 1
		}
		input_word(key, directory, word)
	}
	if (!has_script) {
		input_directory(key, directory, command)
	} else if (directory != "." && directory != "?") {
		input_directory(key, directory, command)
	}
}

# read_script_command reads a script a shell runs or sources, and answers
# the directory the next command runs in.
function read_script_command(key, words, first, count, directory, command,   index_, word, path, next_directory) {
	for (index_ = first + 1; index_ <= count; index_++) {
		word = words[index_]
		if (word == "-c") {
			scan_line(key, words[index_ + 1], directory, 1)
			return directory
		}
		if (word == "-o" || word == "+o") {
			index_++
			continue
		}
		if (substr(word, 1, 1) == "-" || substr(word, 1, 1) == "+") {
			continue
		}
		if (substr(word, 1, 1) == "/" && (command == "source" || command == ".")) {
			has_external_functions = 1
			return directory
		}
		path = resolve(directory, word)
		if (path == "?") {
			run_everything(key, "it runs a script whose path is computed (" word ")")
			return directory
		}
		if (path == "" || !(path in tracked)) {
			run_everything(key, "it runs " word ", which is not a script of the repository")
			return directory
		}
		input_path(key, path)
		next_directory = directory
		if (command == "source" || command == ".") {
			next_directory = source_file(key, path, directory)
		} else {
			enqueue("script", path, "", directory, shell_depth + 1, "")
		}
		for (index_++; index_ <= count; index_++) {
			input_word(key, directory, words[index_])
		}
		return next_directory
	}
	if (command != "source" && command != ".") {
		input_directory(key, directory, command)
	}
	return directory
}

function read_go_command(key, words, first, count, directory,   index_, word, subcommand, named, path) {
	for (index_ = first + 1; index_ <= count; index_++) {
		word = words[index_]
		if (word == "-C") {
			directory = resolve(directory, words[index_ + 1])
			index_++
			continue
		}
		if (substr(word, 1, 1) != "-") {
			subcommand = word
			break
		}
	}
	if (subcommand == "env" || subcommand == "version" || subcommand == "help" || subcommand == "telemetry" || subcommand == "clean") {
		return
	}
	if (subcommand == "install") {
		for (index_++; index_ <= count; index_++) {
			if (index(words[index_], "@") > 0) {
				return
			}
		}
	}
	named = 0
	for (index_++; index_ <= count; index_++) {
		word = words[index_]
		if (substr(word, 1, 1) == "-") {
			if (word == "-o" || word == "-run" || word == "-tags" || word == "-ldflags" || word == "-gcflags" || word == "-count" || word == "-timeout" || word == "-p" || word == "-coverprofile" || word == "-coverpkg" || word == "-bench" || word == "-skip" || word == "-modfile" || word == "-exec") {
				index_++
			}
			continue
		}
		if (word ~ /\.go$/) {
			path = resolve(directory, word)
			if (path == "?" || path == "") {
				input_directory(key, "?", "go " subcommand " " word)
				return
			}
			input_path(key, path)
			path = dir_name(path)
			if (go_module_of(path) != "" && (path in has_go_below)) {
				emit(key, "go\tdir:" path)
			}
			named = 1
			continue
		}
		if (substr(word, 1, 2) == "./" || substr(word, 1, 3) == "../" || word == "." || word == "...") {
			input_go(key, resolve(directory, word), "go " subcommand)
			named = 1
		}
	}
	if (!named) {
		input_go(key, directory, "go " subcommand)
	}
}

function read_go_tool(key, words, first, count, directory, command,   index_, word, named, path) {
	named = 0
	for (index_ = first + 1; index_ <= count; index_++) {
		word = words[index_]
		if (substr(word, 1, 1) == "-") {
			continue
		}
		if (word == "run" || word == "fmt" || word == "check") {
			continue
		}
		path = resolve(directory, word)
		if (path == "?" || path == ".") {
			input_go(key, path, command)
			return
		}
		if (path in tracked_directory) {
			input_go(key, path, command)
			named = 1
		} else if (input_path(key, path)) {
			named = 1
		}
	}
	if (!named) {
		input_go(key, directory, command)
	}
}

function read_cargo_command(key, words, first, count, directory,   index_, word, path) {
	for (index_ = first + 1; index_ <= count; index_++) {
		word = words[index_]
		if (word == "--manifest-path") {
			path = resolve(directory, words[index_ + 1])
			if (path != "" && path != "?") {
				input_path(key, path)
				directory = dir_name(path)
			} else {
				directory = "?"
			}
		} else if (substr(word, 1, 16) == "--manifest-path=") {
			path = resolve(directory, substr(word, 17))
			if (path != "" && path != "?") {
				input_path(key, path)
				directory = dir_name(path)
			} else {
				directory = "?"
			}
		}
	}
	input_directory(key, directory, "cargo")
}

function read_package_manager(key, words, first, count, directory, command,   index_, word, value, filtered) {
	filtered = 0
	for (index_ = first + 1; index_ <= count; index_++) {
		word = words[index_]
		value = ""
		if (word == "-C" || word == "--dir" || word == "--prefix" || word == "--cwd") {
			value = words[++index_]
		} else if (match(word, /^--(dir|prefix|cwd)=/)) {
			value = substr(word, RLENGTH + 1)
		}
		if (value != "") {
			directory = resolve(directory, value)
			continue
		}
		if (word == "--filter" || word == "-F") {
			value = words[++index_]
		} else if (substr(word, 1, 9) == "--filter=") {
			value = substr(word, 10)
		}
		if (value != "") {
			sub(/^\{/, "", value)
			sub(/\}$/, "", value)
			sub(/\.\.\.$/, "", value)
			if (substr(value, 1, 1) == "." && value !~ /[*]/) {
				input_pnpm(key, resolve(directory, value), command " --filter")
				filtered = 1
				continue
			}
			input_directory(key, ".", command " --filter " value)
			return
		}
		if (word == "-r" || word == "--recursive" || word == "-w" || word == "--workspace-root") {
			input_directory(key, ".", command " " word)
			return
		}
	}
	if (!filtered) {
		input_pnpm(key, directory, command)
	}
}

# ---------------------------------------------------------------------------
# make.

function read_make_command(key, words, first, count, directory,   index_, word, make_directory, makefile, targets, target_count, overrides, target_index) {
	make_directory = directory
	makefile = ""
	target_count = 0
	overrides = ""
	for (index_ = first + 1; index_ <= count; index_++) {
		word = words[index_]
		if (word == "-C" || word == "--directory") {
			make_directory = resolve(make_directory, words[++index_])
			continue
		}
		if (substr(word, 1, 2) == "-C" && length(word) > 2) {
			make_directory = resolve(make_directory, substr(word, 3))
			continue
		}
		if (substr(word, 1, 12) == "--directory=") {
			make_directory = resolve(make_directory, substr(word, 13))
			continue
		}
		if (word == "-f" || word == "--file" || word == "--makefile") {
			makefile = words[++index_]
			continue
		}
		if (word == "-j" || word == "-l" || word == "-o" || word == "-W" || word == "-I") {
			if (words[index_ + 1] ~ /^[0-9]+$/ || word != "-j") {
				index_++
			}
			continue
		}
		if (substr(word, 1, 1) == "-") {
			continue
		}
		if (word ~ /^[A-Za-z_][A-Za-z0-9_]*=/) {
			overrides = overrides (overrides == "" ? "" : "\002") word
			continue
		}
		targets[++target_count] = word
	}
	if (make_directory == "?" || make_directory == "") {
		run_everything(key, "it runs make in a directory it computes")
		return
	}
	if (makefile == "") {
		if ((make_directory == "." ? "GNUmakefile" : make_directory "/GNUmakefile") in tracked) {
			makefile = "GNUmakefile"
		} else if ((make_directory == "." ? "makefile" : make_directory "/makefile") in tracked) {
			makefile = "makefile"
		} else {
			makefile = "Makefile"
		}
	}
	makefile = resolve(make_directory, makefile)
	if (makefile == "" || makefile == "?" || !(makefile in tracked)) {
		run_everything(key, "it runs make, and " (makefile == "" ? "the Makefile" : makefile) " is not a tracked file")
		return
	}
	input_path(key, makefile)
	if (target_count == 0) {
		targets[++target_count] = ""
	}
	for (target_index = 1; target_index <= target_count; target_index++) {
		enqueue("make", makefile, targets[target_index], make_directory, shell_depth + 1, overrides)
	}
}

# load_makefile reads a Makefile once: its rules, their prerequisites and
# recipes, its literal variables, and the files it includes.
function load_makefile(makefile, directory,   line, logical, fields, header, colon, targets_text, prerequisites, names, name_count, name_index, current_rules, current_rule_count, recipe_index, include_names, include_count, include_index, included, read_status, value, name, operator) {
	if (makefile in makefile_loaded) {
		return
	}
	makefile_loaded[makefile] = 1
	current_rule_count = 0
	logical = ""
	while ((read_status = (getline line < makefile)) > 0) {
		sub(/\r$/, "", line)
		if (substr(line, 1, 1) == "\t") {
			if (logical != "") {
				logical = ""
			}
			if (current_rule_count > 0) {
				recipe_index = ++makefile_recipe_count[makefile]
				makefile_recipe[makefile, recipe_index] = substr(line, 2)
				while (makefile_recipe[makefile, recipe_index] ~ /\\$/ && (getline line < makefile) > 0) {
					sub(/\r$/, "", line)
					sub(/^\t/, "", line)
					makefile_recipe[makefile, recipe_index] = substr(makefile_recipe[makefile, recipe_index], 1, length(makefile_recipe[makefile, recipe_index]) - 1) " " line
				}
				for (name_index = 1; name_index <= current_rule_count; name_index++) {
					makefile_rule_recipes[makefile, current_rules[name_index]] = makefile_rule_recipes[makefile, current_rules[name_index]] " " recipe_index
				}
			}
			continue
		}
		if (line ~ /\\$/) {
			logical = logical substr(line, 1, length(line) - 1) " "
			continue
		}
		logical = logical line
		line = logical
		logical = ""
		sub(/#.*$/, "", line)
		if (line ~ /^[ \t]*$/) {
			continue
		}
		if (match(line, /^[ \t]*(-include|sinclude|include)[ \t]+/)) {
			current_rule_count = 0
			include_count = split(substr(line, RLENGTH + 1), include_names, /[ \t]+/)
			for (include_index = 1; include_index <= include_count; include_index++) {
				if (include_names[include_index] == "") {
					continue
				}
				if (include_names[include_index] ~ /[$*%]/) {
					makefile_dynamic[makefile] = "it includes " include_names[include_index]
					continue
				}
				included = clean_path(directory == "." ? include_names[include_index] : directory "/" include_names[include_index])
				if (included in tracked) {
					makefile_includes[makefile] = makefile_includes[makefile] "\002" included
				}
			}
			continue
		}
		if (match(line, /^[ \t]*(export[ \t]+|override[ \t]+)?[A-Za-z_][A-Za-z0-9_.]*[ \t]*(\?|:|::|\+|!)?=/)) {
			current_rule_count = 0
			operator = substr(line, 1, RLENGTH)
			name = operator
			sub(/^[ \t]*(export[ \t]+|override[ \t]+)?/, "", name)
			sub(/[ \t]*(\?|:|::|\+|!)?=$/, "", name)
			value = substr(line, RLENGTH + 1)
			sub(/^[ \t]+/, "", value)
			sub(/[ \t]+$/, "", value)
			if (operator ~ /\+=$/ || value ~ /[$`]/) {
				makefile_variable_dynamic[makefile, name] = 1
				delete makefile_variable[makefile, name]
			} else if (operator ~ /\?=$/ && ((makefile, name) in makefile_variable)) {
			} else {
				makefile_variable[makefile, name] = value
				delete makefile_variable_dynamic[makefile, name]
			}
			continue
		}
		colon = index(line, ":")
		if (colon == 0) {
			current_rule_count = 0
			continue
		}
		targets_text = substr(line, 1, colon - 1)
		prerequisites = substr(line, colon + 1)
		sub(/^:/, "", prerequisites)
		if (prerequisites ~ /^[ \t]*[A-Za-z_][A-Za-z0-9_]*[ \t]*(\?|:|\+)?=/) {
			current_rule_count = 0
			continue
		}
		if (index(prerequisites, ";") > 0) {
			value = substr(prerequisites, index(prerequisites, ";") + 1)
			prerequisites = substr(prerequisites, 1, index(prerequisites, ";") - 1)
		} else {
			value = ""
		}
		sub(/\|.*$/, "", prerequisites)
		current_rule_count = 0
		name_count = split(targets_text, names, /[ \t]+/)
		for (name_index = 1; name_index <= name_count; name_index++) {
			if (names[name_index] == "") {
				continue
			}
			if (index(names[name_index], "%") > 0) {
				makefile_has_pattern_rule[makefile] = 1
				continue
			}
			if (substr(names[name_index], 1, 1) == ".") {
				continue
			}
			current_rules[++current_rule_count] = names[name_index]
			makefile_rule[makefile, names[name_index]] = 1
			makefile_prerequisites[makefile, names[name_index]] = makefile_prerequisites[makefile, names[name_index]] " " prerequisites
			if (!(makefile in makefile_first_rule)) {
				makefile_first_rule[makefile] = names[name_index]
			}
		}
		if (value != "" && current_rule_count > 0) {
			recipe_index = ++makefile_recipe_count[makefile]
			makefile_recipe[makefile, recipe_index] = value
			for (name_index = 1; name_index <= current_rule_count; name_index++) {
				makefile_rule_recipes[makefile, current_rules[name_index]] = makefile_rule_recipes[makefile, current_rules[name_index]] " " recipe_index
			}
		}
	}
	close(makefile)
}

# make_rule_file answers the Makefile, of the one named or those it
# includes, that holds a rule for target.
function make_rule_file(makefile, target,   includes, include_count, include_index) {
	if ((makefile, target) in makefile_rule) {
		return makefile
	}
	include_count = split(makefile_includes[makefile], includes, "\002")
	for (include_index = 1; include_index <= include_count; include_index++) {
		if (includes[include_index] == "") {
			continue
		}
		load_makefile(includes[include_index], dir_name(includes[include_index]))
		if ((includes[include_index], target) in makefile_rule) {
			return includes[include_index]
		}
	}
	return ""
}

# expand_make substitutes the literal make variables, a command-line
# override first, $(MAKE) and $(CURDIR), then make's own "$$" escape.
function expand_make(text, makefile, overrides,   override_list, override_count, override_index, name, value, reference, inner) {
	override_count = split(overrides, override_list, "\002")
	gsub(/\$\$/, "\006", text)
	gsub(/\$\(MAKE\)|\$\{MAKE\}/, "make", text)
	gsub(/\$\(CURDIR\)|\$\{CURDIR\}/, root_marker make_unit_directory, text)
	while (match(text, /\$[({][A-Za-z_][A-Za-z0-9_.]*[)}]/)) {
		reference = substr(text, RSTART, RLENGTH)
		inner = substr(reference, 3, length(reference) - 3)
		value = "\003"
		for (override_index = 1; override_index <= override_count; override_index++) {
			name = override_list[override_index]
			if (substr(name, 1, length(inner) + 1) == inner "=") {
				value = substr(name, length(inner) + 2)
			}
		}
		if (value == "\003" && ((makefile, inner) in makefile_variable)) {
			value = makefile_variable[makefile, inner]
		}
		if (value == "\003" || value ~ /[$`]/) {
			# A variable make computes reads as a shell variable nobody
			# assigned: a command it names runs the stage, and a word it
			# is part of names no input.
			value = "\006{" inner "}"
		}
		text = substr(text, 1, RSTART - 1) value substr(text, RSTART + RLENGTH)
	}
	gsub(/\006/, "$", text)
	return text
}

function read_make_target(key, unit,   makefile, target, directory, rule_file, prerequisites, names, count, index_, name, recipes, recipe_count, recipe_index, line, path, saved_depth) {
	makefile = unit_argument[unit]
	target = unit_second[unit]
	directory = unit_directory[unit]
	make_unit_directory = directory
	load_makefile(makefile, dir_name(makefile))
	if (target == "") {
		target = makefile_first_rule[makefile]
		if (target == "") {
			run_everything(key, "it runs make with no target, and " makefile " has no rule to default to")
			return
		}
	}
	rule_file = make_rule_file(makefile, target)
	if (rule_file == "") {
		path = resolve(directory, target)
		if (path != "" && path != "?" && (path in tracked)) {
			input_path(key, path)
			return
		}
		if (makefile in makefile_dynamic) {
			run_everything(key, "make " target " is not a rule " makefile " names, and " makefile_dynamic[makefile])
		} else if (makefile in makefile_has_pattern_rule) {
			run_everything(key, "make " target " comes from a pattern rule of " makefile)
		} else {
			run_everything(key, "make " target " is not a rule of " makefile)
		}
		return
	}
	input_path(key, rule_file)
	prerequisites = expand_make(makefile_prerequisites[rule_file, target], rule_file, unit_overrides[unit])
	count = split(prerequisites, names, /[ \t]+/)
	for (index_ = 1; index_ <= count; index_++) {
		name = names[index_]
		if (name == "") {
			continue
		}
		if (name ~ /[$`%*]/) {
			run_everything(key, "make " target " has a prerequisite computed by make (" name ")")
			return
		}
		if (make_rule_file(makefile, name) != "") {
			enqueue("make", makefile, name, directory, unit_depth[unit] + 1, unit_overrides[unit])
			continue
		}
		input_path(key, resolve(directory, name))
	}
	saved_depth = shell_depth
	shell_depth = unit_depth[unit]
	start_shell(directory, "")
	recipe_count = split(makefile_rule_recipes[rule_file, target], recipes, " ")
	for (recipe_index = 1; recipe_index <= recipe_count; recipe_index++) {
		if (recipes[recipe_index] == "") {
			continue
		}
		line = makefile_recipe[rule_file, recipes[recipe_index]]
		sub(/^[ \t]*[@+-]+/, "", line)
		line = expand_make(line, rule_file, unit_overrides[unit])
		scan_line(key, line, directory, 1)
	}
	shell_depth = saved_depth
}
