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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"go.mau.fi/mautrix-telegram/pkg/connector/ids"
	"go.mau.fi/mautrix-telegram/pkg/connector/telegramfmt"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tg"
)

type directMediaMatrix struct {
	bridgev2.MatrixConnector
	media map[id.ContentURIString]ids.DirectMediaInfo
}

func (m *directMediaMatrix) GenerateContentURI(_ context.Context, mediaID networkid.MediaID) (id.ContentURIString, error) {
	info, err := ids.ParseDirectMediaInfo(mediaID)
	if err != nil {
		return "", err
	}
	mxc := id.ContentURI{Homeserver: "example.com", FileID: string(rune('a' + len(m.media)))}.CUString()
	m.media[mxc] = info
	return mxc, nil
}

func convertRichMessage(t *testing.T, rm tg.RichMessage) (*bridgev2.ConvertedMessage, *directMediaMatrix) {
	t.Helper()
	matrix := &directMediaMatrix{media: map[id.ContentURIString]ids.DirectMediaInfo{}}
	tc := newDeadClient(t)
	tc.main.useDirectMedia = true
	tc.telegramUserID = 42
	tc.telegramFmtParams = &telegramfmt.FormatParams{}
	portal := &bridgev2.Portal{
		Portal: &database.Portal{
			PortalKey: ids.InternalMakePortalKey(ids.PeerTypeUser, 5, 0, "42"),
			Metadata:  &PortalMetadata{},
		},
		Bridge: &bridgev2.Bridge{Matrix: matrix},
	}
	msg := &tg.Message{ID: 100, PeerID: &tg.PeerUser{UserID: 5}}
	msg.SetRichMessage(rm)
	cm, err := tc.convertToMatrix(context.Background(), portal, nil, msg)
	require.NoError(t, err)
	return cm, matrix
}

func testPhoto(photoID int64) *tg.Photo {
	return &tg.Photo{ID: photoID, Sizes: []tg.PhotoSizeClass{&tg.PhotoSize{Type: "x", W: 1280, H: 720, Size: 1000}}}
}

func TestConvertRichMessage_Slideshow(t *testing.T) {
	cm, matrix := convertRichMessage(t, tg.RichMessage{
		Blocks: []tg.PageBlockClass{
			&tg.PageBlockSlideshow{Items: []tg.PageBlockClass{
				&tg.PageBlockPhoto{PhotoID: 2},
				&tg.PageBlockPhoto{PhotoID: 1, Spoiler: true, Caption: tg.PageCaption{Text: &tg.TextPlain{Text: "Second"}}},
				&tg.PageBlockVideo{VideoID: 3},
			}},
			&tg.PageBlockParagraph{Text: &tg.TextBold{Text: &tg.TextPlain{Text: "PAYDAY 3"}}},
		},
		Photos: []tg.PhotoClass{testPhoto(1), testPhoto(2)},
		Documents: []tg.DocumentClass{&tg.Document{ID: 3, MimeType: "video/mp4", Attributes: []tg.DocumentAttributeClass{
			&tg.DocumentAttributeVideo{W: 640, H: 480, Duration: 2},
		}}},
	})
	require.Len(t, cm.Parts, 3)

	first := cm.Parts[0].Content
	assert.Equal(t, event.MsgImage, first.MsgType)
	assert.Equal(t, "**PAYDAY 3**", first.Body)
	assert.Equal(t, "<p><strong>PAYDAY 3</strong></p>", first.FormattedBody)
	assert.Equal(t, "image.jpg", first.FileName)
	assert.Equal(t, 1280, first.Info.Width)
	assert.Equal(t, ids.DirectMediaInfo{PeerType: ids.PeerTypeUser, PeerID: 5, UserID: 42, MessageID: 100, ID: 2}, matrix.media[first.URL])
	assert.Equal(t, first.URL, cm.Parts[0].DBMetadata.(*MessageMetadata).ContentURI)

	second := cm.Parts[1]
	assert.Equal(t, networkid.PartID("1"), second.ID)
	assert.Equal(t, event.MsgImage, second.Content.MsgType)
	assert.Equal(t, "Second", second.Content.Body)
	assert.Equal(t, int64(1), matrix.media[second.Content.URL].ID)
	assert.Contains(t, second.Extra, "page.codeberg.everypizza.msc4193.spoiler")

	third := cm.Parts[2]
	assert.Equal(t, networkid.PartID("2"), third.ID)
	assert.Equal(t, event.MsgVideo, third.Content.MsgType)
	assert.Equal(t, int64(3), matrix.media[third.Content.URL].ID)
}

func TestConvertRichMessage_CollageWithoutText(t *testing.T) {
	cm, _ := convertRichMessage(t, tg.RichMessage{
		Blocks: []tg.PageBlockClass{&tg.PageBlockCollage{Items: []tg.PageBlockClass{&tg.PageBlockPhoto{PhotoID: 1}}}},
		Photos: []tg.PhotoClass{testPhoto(1)},
	})
	require.Len(t, cm.Parts, 1)
	assert.Equal(t, event.MsgImage, cm.Parts[0].Content.MsgType)
	assert.Equal(t, "image.jpg", cm.Parts[0].Content.Body)
}

func TestConvertRichMessage_EmptyContainers(t *testing.T) {
	for _, block := range []tg.PageBlockClass{&tg.PageBlockSlideshow{}, &tg.PageBlockCollage{}} {
		cm, _ := convertRichMessage(t, tg.RichMessage{Blocks: []tg.PageBlockClass{
			block, &tg.PageBlockParagraph{Text: &tg.TextPlain{Text: "Hello"}},
		}})
		require.Len(t, cm.Parts, 1)
		assert.Equal(t, event.MsgText, cm.Parts[0].Content.MsgType)
		assert.Equal(t, "Hello", cm.Parts[0].Content.Body)

		cm, _ = convertRichMessage(t, tg.RichMessage{Blocks: []tg.PageBlockClass{block}})
		require.Len(t, cm.Parts, 1)
		assert.Equal(t, event.MsgNotice, cm.Parts[0].Content.MsgType)
	}
}

func TestConvertRichMessage_UnavailableFiles(t *testing.T) {
	cm, _ := convertRichMessage(t, tg.RichMessage{
		Blocks: []tg.PageBlockClass{
			&tg.PageBlockSlideshow{Items: []tg.PageBlockClass{
				&tg.PageBlockPhoto{PhotoID: 1},
				&tg.PageBlockPhoto{PhotoID: 2},
				&tg.PageBlockVideo{VideoID: 3},
			}},
			&tg.PageBlockParagraph{Text: &tg.TextPlain{Text: "Hello"}},
		},
		Photos: []tg.PhotoClass{&tg.PhotoEmpty{ID: 1}, &tg.Photo{ID: 2}},
	})
	require.Len(t, cm.Parts, 4)
	assert.Equal(t, event.MsgText, cm.Parts[0].Content.MsgType)
	assert.Equal(t, "Hello", cm.Parts[0].Content.Body)
	for _, part := range cm.Parts[1:] {
		assert.Equal(t, event.MsgNotice, part.Content.MsgType)
	}
}

func TestFindRichMessageMedia(t *testing.T) {
	rm := &tg.RichMessage{
		Photos:    []tg.PhotoClass{testPhoto(1), testPhoto(2)},
		Documents: []tg.DocumentClass{&tg.Document{ID: 3}},
	}
	media, err := findRichMessageMedia(rm, 2)
	require.NoError(t, err)
	assert.Equal(t, int64(2), media.(*tg.MessageMediaPhoto).Photo.GetID())
	media, err = findRichMessageMedia(rm, 3)
	require.NoError(t, err)
	assert.Equal(t, int64(3), media.(*tg.MessageMediaDocument).Document.GetID())
	_, err = findRichMessageMedia(rm, 4)
	assert.ErrorIs(t, err, errMediaNotAvailable)
}

func TestCopyRichMediaSpoiler(t *testing.T) {
	from := &tg.MessageMediaPhoto{}
	to := &tg.MessageMediaPhoto{}
	copyRichMediaSpoiler(from, to)
	assert.False(t, to.GetSpoiler())
	from.SetSpoiler(true)
	copyRichMediaSpoiler(from, to)
	assert.True(t, to.GetSpoiler())
	copyRichMediaSpoiler(from, nil)
}
