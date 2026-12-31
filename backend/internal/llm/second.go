package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// The instruction for a second version is the one the text was written with,
// and this after it.
const secondInstruction = `

Task: second
This time the text is already written: it is your answer above. Write a second version of it for an A/B test: one half of the customers gets the first and the other half gets yours. Yours says the same and promises the same, with every word of the promise's condition, and nothing more. It differs in how it says it: another opening after the greeting, another order, other sentences. Do not only swap single words. The greeting with its placeholder, the word the customer is addressed with, the tone the brief asks for and the limits stay.`

// Another writes a second version of a text. When code refused the last one,
// asked.Draft and asked.Feedback have it and the reasons. The request passes
// Before and After as every other one does.
func (c *Client) Another(ctx context.Context, channel string, asked Asked, text Text) (Text, string, error) {
	what, shape := "SMS", smsShape
	if channel == "email" {
		what, shape = "e-mail", emailShape
	}
	draft, feedback := asked.Draft, asked.Feedback
	asked.Draft, asked.Feedback = Text{}, ""
	messages := append(message(asked, false),
		anthropic.NewAssistantMessage(anthropic.NewTextBlock(asJSON(channel, text))),
		anthropic.NewUserMessage(anthropic.NewTextBlock("Write the second version.")))
	if feedback != "" {
		messages = append(messages, anthropic.NewAssistantMessage(anthropic.NewTextBlock(asJSON(channel, draft))),
			anthropic.NewUserMessage(anthropic.NewTextBlock("<refused>\n"+feedback+"\n</refused>")))
	}
	effort := anthropic.OutputConfigEffortLow
	if c.TextEffort != "" {
		effort = anthropic.OutputConfigEffort(c.TextEffort)
	}
	answer, model, err := c.ask(ctx, channel+" second", textMaxTokens, anthropic.MessageNewParams{
		System:       []anthropic.TextBlockParam{{Text: fmt.Sprintf(textInstruction, what, channel, shape) + secondInstruction}},
		Messages:     messages,
		OutputConfig: anthropic.OutputConfigParam{Effort: effort},
	}, nil)
	if err != nil {
		return Text{}, "", err
	}
	var second Text
	if err := decodeStrictly(answer, &second); err != nil {
		return Text{}, "", Failure{Kind: Shape, Err: fmt.Errorf("the second %s is not the JSON that was asked for: %w", what, err)}
	}
	if strings.TrimSpace(second.Body) == "" || (channel == "email") != (strings.TrimSpace(second.Subject) != "") {
		return Text{}, "", Failure{Kind: Shape, Err: errors.New("the second text has no body, or a subject where none belongs")}
	}
	return second, model, nil
}
