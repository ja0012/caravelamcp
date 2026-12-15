// Package youtube provides read-only YouTube Data API v3 tools: search
// videos, channel and video statistics, a channel's uploads, and a
// video's top comment threads. Uses the generated
// google.golang.org/api/youtube/v3 client and the shared OAuth token
// (youtube.readonly scope).
package youtube

import (
	"context"
	"fmt"

	"google.golang.org/api/option"
	"google.golang.org/api/youtube/v3"

	"caravelamcp/internal/auth"
	"caravelamcp/internal/config"
)

func service(ctx context.Context) (*youtube.Service, error) {
	ts, err := auth.TokenSource(ctx)
	if err != nil {
		return nil, err
	}
	return youtube.NewService(ctx, option.WithTokenSource(ts))
}

type SearchVideosArgs struct {
	config.AccountArg
	config.ViewArg
	Query      string `json:"query" jsonschema:"the search text"`
	MaxResults int64  `json:"max_results,omitempty" jsonschema:"defaults to 10"`
	Order      string `json:"order,omitempty" jsonschema:"relevance, date, viewCount, rating, or title; defaults to relevance"`
}

// SearchVideos searches YouTube videos.
func SearchVideos(ctx context.Context, args SearchVideosArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	maxResults := args.MaxResults
	if maxResults == 0 {
		maxResults = 10
	}
	order := args.Order
	if order == "" {
		order = "relevance"
	}
	resp, err := svc.Search.List([]string{"snippet"}).
		Q(args.Query).
		Type("video").
		MaxResults(maxResults).
		Order(order).
		Do()
	if err != nil {
		return nil, fmt.Errorf("yt search_videos: %w", err)
	}
	return resp, nil
}

type ChannelIDArgs struct {
	config.AccountArg
	ChannelID string `json:"channel_id" jsonschema:"looks like UCxxxxxxxxxxxxxxxxxxxxxx; use search_videos or list_channel_videos first if you only have a handle/name"`
}

// GetChannelStats returns subscriber count, view count, video count and
// snippet for a channel.
func GetChannelStats(ctx context.Context, args ChannelIDArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Channels.List([]string{"snippet", "statistics", "contentDetails"}).Id(args.ChannelID).Do()
	if err != nil {
		return nil, fmt.Errorf("yt get_channel_stats: %w", err)
	}
	return resp, nil
}

type ListChannelVideosArgs struct {
	config.AccountArg
	config.ViewArg
	ChannelID  string `json:"channel_id" jsonschema:"the channel id (starts with UC...)"`
	MaxResults int64  `json:"max_results,omitempty" jsonschema:"defaults to 25"`
}

// ListChannelVideos lists a channel's uploaded videos, most recent first.
func ListChannelVideos(ctx context.Context, args ListChannelVideosArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	maxResults := args.MaxResults
	if maxResults == 0 {
		maxResults = 25
	}
	channel, err := svc.Channels.List([]string{"contentDetails"}).Id(args.ChannelID).Do()
	if err != nil {
		return nil, fmt.Errorf("yt list_channel_videos: %w", err)
	}
	if len(channel.Items) == 0 {
		return map[string]any{"items": []any{}}, nil
	}
	uploadsPlaylist := channel.Items[0].ContentDetails.RelatedPlaylists.Uploads
	resp, err := svc.PlaylistItems.List([]string{"snippet", "contentDetails"}).
		PlaylistId(uploadsPlaylist).
		MaxResults(maxResults).
		Do()
	if err != nil {
		return nil, fmt.Errorf("yt list_channel_videos: %w", err)
	}
	return resp, nil
}

type VideoIDArgs struct {
	config.AccountArg
	VideoID string `json:"video_id" jsonschema:"the 11-character video id (from a watch?v= URL or yt_search_videos)"`
}

// GetVideoStats returns view/like/comment counts, duration and snippet for one video.
func GetVideoStats(ctx context.Context, args VideoIDArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Videos.List([]string{"snippet", "statistics", "contentDetails"}).Id(args.VideoID).Do()
	if err != nil {
		return nil, fmt.Errorf("yt get_video_stats: %w", err)
	}
	return resp, nil
}

type ListVideoCommentsArgs struct {
	config.AccountArg
	config.ViewArg
	VideoID    string `json:"video_id" jsonschema:"the 11-character video id"`
	MaxResults int64  `json:"max_results,omitempty" jsonschema:"defaults to 20"`
}

// ListVideoComments lists top-level comment threads on a video, most relevant first.
func ListVideoComments(ctx context.Context, args ListVideoCommentsArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	maxResults := args.MaxResults
	if maxResults == 0 {
		maxResults = 20
	}
	resp, err := svc.CommentThreads.List([]string{"snippet"}).
		VideoId(args.VideoID).
		MaxResults(maxResults).
		Order("relevance").
		Do()
	if err != nil {
		return nil, fmt.Errorf("yt list_video_comments: %w", err)
	}
	return resp, nil
}
