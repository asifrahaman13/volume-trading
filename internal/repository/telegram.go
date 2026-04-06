// Package repository provides data storage and external service abstractions.
package repository

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/message/html"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

// TelegramRepository provides Telegram MTProto operations.
type TelegramRepository struct {
	client        *telegram.Client
	api           *tg.Client
	sender        *message.Sender
	uploader      *uploader.Uploader
	config        config.TelegramConfig
	logger        *logger.Logger
	mu            sync.Mutex
	connected     bool
	chatInputPeer tg.InputPeerClass
}

// Compile-time interface verification
var _ interfaces.TelegramRepository = (*TelegramRepository)(nil)

// NewTelegramRepository creates a new Telegram repository.
func NewTelegramRepository(cfg config.TelegramConfig, log *logger.Logger) (*TelegramRepository, error) {
	if !cfg.Enabled {
		return nil, fmt.Errorf("telegram is not enabled (missing credentials)")
	}

	// Create session storage
	sessionStorage := &session.FileStorage{
		Path: cfg.SessionFile,
	}

	// Create client
	client := telegram.NewClient(cfg.APIID, cfg.APIHash, telegram.Options{
		SessionStorage: sessionStorage,
	})

	repo := &TelegramRepository{
		client: client,
		config: cfg,
		logger: log,
	}

	return repo, nil
}

// Connect establishes connection to Telegram and authenticates if needed.
func (r *TelegramRepository) Connect(ctx context.Context) error {
	r.mu.Lock()
	if r.connected {
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()

	return r.client.Run(ctx, func(ctx context.Context) error {
		// Get API client
		r.api = r.client.API()

		// Check if already authorized
		status, err := r.client.Auth().Status(ctx)
		if err != nil {
			return fmt.Errorf("failed to get auth status: %w", err)
		}

		if !status.Authorized {
			// Need to authenticate
			if err := r.authenticate(ctx); err != nil {
				return fmt.Errorf("authentication failed: %w", err)
			}
		}

		// Create sender and uploader
		r.sender = message.NewSender(r.api)
		r.uploader = uploader.NewUploader(r.api)

		// Resolve chat peer
		if err := r.resolveChatPeer(ctx); err != nil {
			return fmt.Errorf("failed to resolve chat peer: %w", err)
		}

		r.mu.Lock()
		r.connected = true
		r.mu.Unlock()

		r.logger.Info().
			Int64("chat_id", r.config.ChatID).
			Msg("✅ Telegram connected and authenticated")

		// Keep connection alive
		<-ctx.Done()

		r.mu.Lock()
		r.connected = false
		r.mu.Unlock()

		return ctx.Err()
	})
}

// authenticate performs phone-based authentication with OTP.
func (r *TelegramRepository) authenticate(ctx context.Context) error {
	r.logger.Info().Msg("🔐 Telegram authentication required")

	// Create terminal code prompt
	codePrompt := func(ctx context.Context, sentCode *tg.AuthSentCode) (string, error) {
		fmt.Printf("\n📱 Enter the code sent to %s: ", r.config.Phone)
		reader := bufio.NewReader(os.Stdin)
		code, err := reader.ReadString('\n')
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(code), nil
	}

	// Create auth flow
	flow := auth.NewFlow(
		auth.Constant(r.config.Phone, "", auth.CodeAuthenticatorFunc(codePrompt)),
		auth.SendCodeOptions{},
	)

	if err := r.client.Auth().IfNecessary(ctx, flow); err != nil {
		return fmt.Errorf("auth flow failed: %w", err)
	}

	r.logger.Info().Msg("✅ Telegram authentication successful")
	return nil
}

// resolveChatPeer resolves the chat ID to an InputPeer.
func (r *TelegramRepository) resolveChatPeer(ctx context.Context) error {
	chatID := r.config.ChatID

	// Determine peer type based on ID format
	if chatID > 0 {
		// User chat
		r.chatInputPeer = &tg.InputPeerUser{UserID: chatID}
	} else if chatID < -1000000000000 {
		// Channel/Supergroup (starts with -100)
		channelID := -chatID - 1000000000000

		// Get dialogs to find the channel with its access hash
		r.logger.Debug().Int64("channel_id", channelID).Msg("Looking for channel in dialogs")

		dialogs, err := r.api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
			OffsetPeer: &tg.InputPeerEmpty{},
			Limit:      100,
		})
		if err != nil {
			return fmt.Errorf("failed to get dialogs: %w", err)
		}

		// Extract chats from dialogs response
		var chats []tg.ChatClass
		switch d := dialogs.(type) {
		case *tg.MessagesDialogs:
			chats = d.Chats
		case *tg.MessagesDialogsSlice:
			chats = d.Chats
		}

		// Find our channel
		var foundChannel *tg.Channel
		for _, chat := range chats {
			if channel, ok := chat.(*tg.Channel); ok {
				if channel.ID == channelID {
					foundChannel = channel
					break
				}
			}
		}

		if foundChannel == nil {
			return fmt.Errorf("channel %d not found in dialogs - make sure you've joined/opened the channel in Telegram first", channelID)
		}

		r.chatInputPeer = &tg.InputPeerChannel{
			ChannelID:  foundChannel.ID,
			AccessHash: foundChannel.AccessHash,
		}
		r.logger.Info().Str("channel", foundChannel.Title).Int64("id", foundChannel.ID).Msg("Channel resolved")
	} else {
		// Regular group
		r.chatInputPeer = &tg.InputPeerChat{ChatID: -chatID}
	}

	return nil
}

// SendMessage sends a text message to the configured chat.
func (r *TelegramRepository) SendMessage(ctx context.Context, text string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.connected {
		return 0, fmt.Errorf("telegram not connected")
	}

	updates, err := r.sender.To(r.chatInputPeer).Text(ctx, text)
	if err != nil {
		return 0, fmt.Errorf("failed to send message: %w", err)
	}

	// Extract message ID from updates
	msgID := extractMessageID(updates)
	return msgID, nil
}

// SendHTMLMessage sends a formatted message with HTML styling.
func (r *TelegramRepository) SendHTMLMessage(ctx context.Context, text string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.connected {
		return 0, fmt.Errorf("telegram not connected")
	}

	// Use HTML parser for formatting
	updates, err := r.sender.To(r.chatInputPeer).StyledText(ctx, html.String(nil, text))
	if err != nil {
		return 0, fmt.Errorf("failed to send message: %w", err)
	}

	msgID := extractMessageID(updates)
	return msgID, nil
}

// SendPhoto sends a photo with optional caption.
func (r *TelegramRepository) SendPhoto(ctx context.Context, photoData []byte, filename, caption string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.connected {
		return 0, fmt.Errorf("telegram not connected")
	}

	// Upload the photo
	file, err := r.uploader.FromBytes(ctx, filename, photoData)
	if err != nil {
		return 0, fmt.Errorf("failed to upload photo: %w", err)
	}

	// Send as photo using raw API
	updates, err := r.api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
		Peer: r.chatInputPeer,
		Media: &tg.InputMediaUploadedPhoto{
			File: file,
		},
		Message:  caption,
		RandomID: time.Now().UnixNano(),
	})
	if err != nil {
		return 0, fmt.Errorf("failed to send photo: %w", err)
	}

	msgID := extractMessageID(updates)
	return msgID, nil
}

// SendMediaGroup sends multiple photos as an album.
func (r *TelegramRepository) SendMediaGroup(ctx context.Context, photos []models.PhotoInput) ([]int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.connected {
		return nil, fmt.Errorf("telegram not connected")
	}

	if len(photos) == 0 {
		return nil, fmt.Errorf("no photos to send")
	}

	// Log photo sizes for debugging
	for i, photo := range photos {
		r.logger.Debug().
			Int("index", i).
			Str("filename", photo.Filename).
			Int("data_size", len(photo.Data)).
			Msg("Uploading photo to Telegram")
	}

	// Send photos individually (more reliable than media group)
	var msgIDs []int
	for i, photo := range photos {
		// Skip empty photos
		if len(photo.Data) == 0 {
			r.logger.Warn().Int("index", i).Str("filename", photo.Filename).Msg("Skipping empty photo")
			continue
		}

		// Upload the photo
		file, err := r.uploader.FromBytes(ctx, photo.Filename, photo.Data)
		if err != nil {
			r.logger.Warn().Err(err).Int("index", i).Msg("Failed to upload photo")
			continue
		}

		// Send as individual photo
		updates, err := r.api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
			Peer: r.chatInputPeer,
			Media: &tg.InputMediaUploadedPhoto{
				File: file,
			},
			Message:  photo.Caption,
			RandomID: time.Now().UnixNano() + int64(i),
		})
		if err != nil {
			r.logger.Warn().Err(err).Int("index", i).Str("filename", photo.Filename).Msg("Failed to send photo")
			continue
		}

		msgID := extractMessageID(updates)
		msgIDs = append(msgIDs, msgID)
	}

	if len(msgIDs) == 0 {
		return nil, fmt.Errorf("failed to send any photos")
	}

	return msgIDs, nil
}

// Close closes the Telegram connection.
func (r *TelegramRepository) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.connected = false
	r.logger.Info().Msg("🔌 Telegram connection closed")
	return nil
}

// IsConnected returns whether the client is connected.
func (r *TelegramRepository) IsConnected() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.connected
}

// extractMessageID extracts the message ID from updates.
func extractMessageID(updates tg.UpdatesClass) int {
	switch u := updates.(type) {
	case *tg.Updates:
		for _, update := range u.Updates {
			if msg, ok := update.(*tg.UpdateMessageID); ok {
				return msg.ID
			}
		}
	case *tg.UpdateShortSentMessage:
		return u.ID
	}
	return 0
}

// SaveSession saves the current session to a file (for debugging).
func (r *TelegramRepository) SaveSession() error {
	data, err := json.MarshalIndent(map[string]interface{}{
		"connected": r.connected,
		"chat_id":   r.config.ChatID,
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(r.config.SessionFile+".info", data, 0600)
}
