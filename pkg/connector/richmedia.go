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

package connector

import (
	"context"
	"fmt"
	"strings"

	"github.com/rs/zerolog"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/event"

	"go.mau.fi/mautrix-telegram/pkg/connector/telegramfmt"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tg"
)

// richMessageToParts builds the message parts for a rich message. Like albums, each photo or video is its own part.
// The text is the caption of the first one.
func (tc *TelegramClient) richMessageToParts(
	ctx context.Context,
	portal *bridgev2.Portal,
	intent bridgev2.MatrixAPI,
	msg *tg.Message,
	rm *tg.RichMessage,
	content *event.MessageEventContent,
	richMedia []telegramfmt.RichTextMedia,
) []*bridgev2.ConvertedMessagePart {
	var parts []*bridgev2.ConvertedMessagePart
	for _, item := range richMedia {
		part, _ := tc.convertMediaRequiringUpload(ctx, portal, intent, msg, richTextMediaToMessageMedia(ctx, rm, item), true)
		if item.Caption != nil {
			part = bridgev2.MergeCaption(&bridgev2.ConvertedMessagePart{
				Type:    event.EventMessage,
				Content: item.Caption,
			}, part)
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 && content.FormattedBody == "" && content.Body == "" {
		return nil
	} else if len(parts) > 0 && strings.TrimSpace(content.Body) == "" {
		return parts
	}
	textPart := &bridgev2.ConvertedMessagePart{
		Type:    event.EventMessage,
		Content: content,
	}
	// The first part may also be an error notice, which shouldn't swallow the text.
	if len(parts) > 0 && parts[0].Content.MsgType.IsMedia() {
		parts[0] = bridgev2.MergeCaption(textPart, parts[0])
		return parts
	}
	return append([]*bridgev2.ConvertedMessagePart{textPart}, parts...)
}

// richTextMediaToMessageMedia wraps an item of a rich message in the equivalent normal message media.
// If the file isn't available, the wrapper is left empty and will be converted into an error notice.
func richTextMediaToMessageMedia(ctx context.Context, rm *tg.RichMessage, item telegramfmt.RichTextMedia) tg.MessageMediaClass {
	if item.PhotoID != 0 {
		photo := findRichMessagePhoto(rm, item.PhotoID)
		if photo == nil {
			zerolog.Ctx(ctx).Warn().Int64("photo_id", item.PhotoID).Msg("Photo not found in rich message")
			return &tg.MessageMediaPhoto{}
		}
		media := &tg.MessageMediaPhoto{Photo: photo}
		media.SetSpoiler(item.Spoiler)
		return media
	}
	document := findRichMessageDocument(rm, item.DocumentID)
	if document == nil {
		zerolog.Ctx(ctx).Warn().Int64("document_id", item.DocumentID).Msg("Document not found in rich message")
		return &tg.MessageMediaDocument{}
	}
	media := &tg.MessageMediaDocument{Document: document}
	media.SetSpoiler(item.Spoiler)
	return media
}

func findRichMessagePhoto(rm *tg.RichMessage, photoID int64) *tg.Photo {
	for _, item := range rm.Photos {
		photo, ok := item.(*tg.Photo)
		if !ok || photo.ID != photoID {
			continue
		}
		for _, size := range photo.Sizes {
			if _, isEmpty := size.(*tg.PhotoSizeEmpty); !isEmpty {
				return photo
			}
		}
	}
	return nil
}

func findRichMessageDocument(rm *tg.RichMessage, documentID int64) *tg.Document {
	for _, item := range rm.Documents {
		if document, ok := item.(*tg.Document); ok && document.ID == documentID {
			return document
		}
	}
	return nil
}

func findRichMessageMedia(rm *tg.RichMessage, mediaID int64) (tg.MessageMediaClass, error) {
	if photo := findRichMessagePhoto(rm, mediaID); photo != nil {
		return &tg.MessageMediaPhoto{Photo: photo}, nil
	} else if document := findRichMessageDocument(rm, mediaID); document != nil {
		return &tg.MessageMediaDocument{Document: document}, nil
	}
	available := make([]int64, 0, len(rm.Photos)+len(rm.Documents))
	for _, item := range rm.Photos {
		available = append(available, item.GetID())
	}
	for _, item := range rm.Documents {
		available = append(available, item.GetID())
	}
	return nil, fmt.Errorf("%w: media %d not found in rich message (has %v)", errMediaNotAvailable, mediaID, available)
}

// copyRichMediaSpoiler keeps the spoiler flag when media is refetched,
// as it's in the blocks rather than next to the file in rich messages.
func copyRichMediaSpoiler(from, to tg.MessageMediaClass) {
	if s, ok := from.(spoilable); !ok || !s.GetSpoiler() {
		return
	}
	switch media := to.(type) {
	case *tg.MessageMediaPhoto:
		media.SetSpoiler(true)
	case *tg.MessageMediaDocument:
		media.SetSpoiler(true)
	}
}
