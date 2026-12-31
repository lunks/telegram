// mautrix-telegram - A Matrix-Telegram puppeting bridge.
// Copyright (C) 2026 Tulir Asokan
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package telegramfmt_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.mau.fi/mautrix-telegram/pkg/connector/telegramfmt"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tg"
)

func plain(text string) tg.RichTextClass {
	return &tg.TextPlain{Text: text}
}

func parseBlocks(blocks ...tg.PageBlockClass) (body, html string, media []telegramfmt.RichTextMedia) {
	content, media := telegramfmt.ParseRichText(context.Background(), &tg.RichMessage{Blocks: blocks}, telegramfmt.FormatParams{})
	return content.Body, content.FormattedBody, media
}

func TestParseRichText_MediaContainers(t *testing.T) {
	containers := map[string]func(caption tg.PageCaption, items ...tg.PageBlockClass) tg.PageBlockClass{
		"slideshow": func(caption tg.PageCaption, items ...tg.PageBlockClass) tg.PageBlockClass {
			return &tg.PageBlockSlideshow{Items: items, Caption: caption}
		},
		"collage": func(caption tg.PageCaption, items ...tg.PageBlockClass) tg.PageBlockClass {
			return &tg.PageBlockCollage{Items: items, Caption: caption}
		},
	}
	noCaption := tg.PageCaption{Text: &tg.TextEmpty{}, Credit: &tg.TextEmpty{}}
	for name, container := range containers {
		t.Run(name, func(t *testing.T) {
			t.Run("items in order", func(t *testing.T) {
				_, html, media := parseBlocks(
					container(
						tg.PageCaption{Text: plain("Both <1>"), Credit: plain("Someone")},
						&tg.PageBlockPhoto{PhotoID: 1, Caption: tg.PageCaption{Text: &tg.TextBold{Text: plain("First")}, Credit: &tg.TextEmpty{}}},
						&tg.PageBlockVideo{VideoID: 2, Spoiler: true, Caption: noCaption},
						&tg.PageBlockPhoto{PhotoID: 3},
					),
					&tg.PageBlockParagraph{Text: plain("Hello")},
				)
				assert.Equal(t, "<p>Both &lt;1&gt;</p><p><em>Someone</em></p><p>Hello</p>", html)
				require.Len(t, media, 3)
				assert.Equal(t, int64(1), media[0].PhotoID)
				require.NotNil(t, media[0].Caption)
				assert.Equal(t, "**First**", media[0].Caption.Body)
				assert.Equal(t, "<p><strong>First</strong></p>", media[0].Caption.FormattedBody)
				assert.Equal(t, telegramfmt.RichTextMedia{DocumentID: 2, Spoiler: true}, media[1])
				assert.Equal(t, telegramfmt.RichTextMedia{PhotoID: 3}, media[2])
			})
			t.Run("empty", func(t *testing.T) {
				for _, caption := range []tg.PageCaption{{}, noCaption, {Text: &tg.TextConcat{Texts: []tg.RichTextClass{plain("")}}}} {
					body, html, media := parseBlocks(container(caption))
					assert.Empty(t, body)
					assert.Empty(t, html)
					assert.Empty(t, media)
				}
			})
			t.Run("nested", func(t *testing.T) {
				_, html, media := parseBlocks(&tg.PageBlockBlockquoteBlocks{Blocks: []tg.PageBlockClass{
					container(noCaption, container(noCaption, &tg.PageBlockPhoto{PhotoID: 1}), &tg.PageBlockPhoto{PhotoID: 2}),
				}})
				assert.Equal(t, "<blockquote></blockquote>", html)
				assert.Equal(t, []telegramfmt.RichTextMedia{{PhotoID: 1}, {PhotoID: 2}}, media)
			})
			t.Run("unknown items", func(t *testing.T) {
				_, html, media := parseBlocks(container(noCaption, &tg.PageBlockMap{}, nil, &tg.PageBlockPhoto{PhotoID: 1}))
				assert.Contains(t, html, "Unsupported block type: <code>*tg.PageBlockMap</code>")
				assert.Equal(t, []telegramfmt.RichTextMedia{{PhotoID: 1}}, media)
			})
			t.Run("custom emojis", func(t *testing.T) {
				assert.Equal(t, []int64{10, 11}, telegramfmt.FindRichTextCustomEmojis([]tg.PageBlockClass{container(
					tg.PageCaption{Text: &tg.TextCustomEmoji{DocumentID: 10}},
					&tg.PageBlockPhoto{Caption: tg.PageCaption{Credit: &tg.TextCustomEmoji{DocumentID: 11}}},
				)}))
			})
		})
	}
}
