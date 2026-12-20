package main

import _ "embed"

//go:embed templates/subject.txt
var exampleMailSubject string

//go:embed templates/message.txt
var exampleMailText string

//go:embed templates/message.html
var exampleMailHTML string
