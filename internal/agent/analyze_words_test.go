package agent

import (
	"context"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/taskplan"
)

func TestAsksToAnalyseByTheBooks(t *testing.T) {
	names := []string{"main.py"}
	for _, m := range []string{
		"как от всички книги в базата ще го анализираш",
		"провери го отново от всички книги",
		"анализирай кода според книгите",
		"какво мислиш за main.py според библиотеката",
		"оцени това по книгите",
		"what do you think of this according to my books",
		"как ще го анализираш според базата",
		// The real message of 29.11 17:17: "разкачих" is no adding to the library (P65).
		"провери го отново,сега разкачих книгата и искам да проверя как от всички книги в базата ще го анализираш",
		"прикачих го, анализирай го според книгите",
	} {
		assert.True(t, asksToAnalyseByTheBooks(m, names), m)
	}
	for _, m := range []string{
		"според книгите как да го преструктурирам",
		"провери от книгите какво е стоицизъм",
		"добави го в библиотеката и го анализирай според книгите",
		"анализирай го",
		"какво мислиш за времето според книгите",
		"запиши анализа на кода от книгите във файл",
		"създай файл с анализ на кода според книгите",
		"",
	} {
		assert.False(t, asksToAnalyseByTheBooks(m, names), m)
	}
}

const allBooksQuestion = "как от всички книги в базата ще го анализираш"

// "Как от всички книги в базата ще го анализираш" with main.py attached (2026-11-29, 17:17): the road of
// the button - the books of the file's subject in the note, nothing forced, no plan.
func TestAnAnalysisInWordsTakesTheRoadOfTheButton(t *testing.T) {
	e := newAttachmentEnv(t)
	e.seedBook(t, "Python Cookbook.pdf", "programming", "Use asyncio tasks to keep a GUI responsive.")
	e.attach(t, e.userID, "aw1", "main.py", flutterApp)
	store := taskplan.NewStore(e.db)
	e.reg.WithPlans(store)
	model := analysisModel(t, docTopic{Category: "programming", Keywords: []string{"asyncio", "GUI"}, Language: "python"})
	o := analysisOrchestrator(t, e, model)
	o.groups, o.plans = append(o.groups, planGroup()), store
	tools := o.turnTools()
	require.Equal(t, planStubTool, forcedFirstTool(tools, allBooksQuestion), "without the road of the button the plan was forced")

	out := sendMessage(t, o, e.userID, "aw1", allBooksQuestion)

	require.NotEmpty(t, model.Requests)
	assert.Nil(t, model.Requests[0].ToolChoice, "nothing is forced: no plan, no search")
	note := lastUserOf(t, model)
	assert.Contains(t, note, `the person asked for an analysis by the books - analyse the attached file "main.py"`)
	assert.Contains(t, note, "Use asyncio tasks to keep a GUI responsive.")
	assert.Contains(t, out, "Анализът е готов.")
}

// The road of the button is a turn of "Анализ": nothing is forced even with a short note, and no line
// of an unread file goes under the answer (attachmentReport).
func TestAnAnalysisInWordsIsATurnOfTheButton(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "aw5", "main.py", flutterApp)
	model := analysisModel(t, docTopic{Category: "programming", Language: "python"})
	o := analysisOrchestrator(t, e, model)
	ctx, turn := e.turn("aw5", false)
	history := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: allBooksQuestion}}

	got := o.analyse(ctx, e.userID, "aw5", allBooksQuestion, []promptFile{{Name: "main.py"}}, true, turn, history)

	assert.Equal(t, ModeAnalyze, turn.modeName())
	assert.Contains(t, got[len(got)-1].Content, "the person asked for an analysis by the books")
}

// The button says so in its note; without a file the words take no road of the button.
func TestTheButtonAndAQuestionWithoutAFile(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "aw2", "main.py", flutterApp)
	model := analysisModel(t, docTopic{Category: "programming", Language: "python"})
	analyse(t, analysisOrchestrator(t, e, model), e, "aw2", "анализирай")
	assert.Contains(t, lastUserOf(t, model), `the person pressed the button "Анализ" - analyse the attached file "main.py"`)

	model = analysisModel(t, docTopic{Category: "programming", Language: "python"})
	sendMessage(t, analysisOrchestrator(t, e, model), e.userID, "aw3", allBooksQuestion)
	require.NotEmpty(t, model.Requests)
	assert.NotContains(t, lastUserOf(t, model), "analyse the attached file")
	assert.Empty(t, model.topicRead, "no topic was read: there is no file")
}

func TestCodeSubject(t *testing.T) {
	assert.Equal(t, "Python asyncio flet", codeSubject("main.py", flutterApp))
	assert.Equal(t, "Python httpx pandas numpy flet torch", codeSubject("app.py",
		"from __future__ import annotations\nimport os, sys\nimport httpx as h\nfrom pandas.io import x\nimport numpy\nfrom . import local\nimport httpx\nimport flet\nimport torch\nimport scipy\n"),
		"the standard and the local ones are left out, each one once; at most five")
	assert.Equal(t, "Go go-openai uuid", codeSubject("server.go",
		"package main\n\nimport (\n\t\"context\"\n\t\"fmt\"\n\n\topenai \"github.com/sashabaranov/go-openai\"\n\t\"github.com/google/uuid\"\n)\n"))
	assert.Equal(t, "Go pgx", codeSubject("db.go", "package db\nimport \"github.com/jackc/pgx\"\n"))
	assert.Equal(t, "JavaScript react express angular", codeSubject("app.js",
		"import React from 'react';\nconst app = require(\"express\");\nimport { x } from './local';\nimport y from '@angular/core'\nimport fs from 'node:fs'\n"))
	assert.Equal(t, "Rust", codeSubject("lib.rs", "use std::io;\n"))
	assert.Equal(t, "", codeSubject("notes.md", "import this\n"))
}

// "main.py" as the query of a search of the books (2026-11-29, 17:15, a conversation pinned to a
// book): the subject of the file is searched, and the result says so.
func TestTheNameOfAnAttachedFileSearchesItsSubject(t *testing.T) {
	e := newAttachmentEnv(t)
	e.seedBook(t, "Python Cookbook.pdf", "programming", "Use asyncio tasks to keep a GUI responsive.")
	e.attach(t, e.userID, "aw4", "main.py", flutterApp)
	ctx, _ := e.turn("aw4", false)
	ctx = context.WithValue(ctx, api.ParsedUserIDKey, e.userID)

	assert.Equal(t, "Python asyncio flet", e.reg.attachedCodeSubject(ctx, e.userID, "MAIN.PY"))
	e.attach(t, e.userID, "aw4", "my app.py", "import flet\n")
	e.attach(t, e.userID, "aw4", "Dockerfile", "FROM golang:1.25\n")
	e.attach(t, e.userID, "aw4", "notes.txt", "import flet\n")
	assert.Equal(t, "Python flet", e.reg.attachedCodeSubject(ctx, e.userID, "my app.py"), "a name with a space")
	assert.Equal(t, "Docker", e.reg.attachedCodeSubject(ctx, e.userID, "dockerfile"), "a name without a dot")
	for _, q := range []string{"main", "main.py and more", "other.py", "notes.txt", ""} {
		assert.Empty(t, e.reg.attachedCodeSubject(ctx, e.userID, q), q)
	}

	res, err := e.reg.ExecuteTool(ctx, searchDocumentsTool, map[string]interface{}{"query": "main.py", "query_en": "main.py"})
	require.NoError(t, err)
	got := resultMap(t, res)
	assert.Equal(t, "Python asyncio flet (the subject of the attached file main.py)", got["searched_for"])

	res, err = e.reg.ExecuteTool(ctx, searchDocumentsTool, map[string]interface{}{"query": "asyncio GUI"})
	require.NoError(t, err)
	assert.NotContains(t, resultMap(t, res), "searched_for", "a query of words is searched as it is")
}
