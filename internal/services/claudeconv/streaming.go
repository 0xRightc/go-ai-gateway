package claudeconv

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"go-ai-gateway/internal/services/sse"
)

type BlockType string

const (
	BlockThinking BlockType = "thinking"
	BlockToolUse  BlockType = "tool_use"
	BlockText     BlockType = "text"
)

type BlockMetadata struct {
	outputIndex int64
	blockType   BlockType

	initialArgs jsontext.Value
	itemID      string

	callID string
	Name   string

	buf       bytes.Buffer
	signature string
}

type statefulData struct {
	statefulID string
	createdAt  int64
	model      string
	usage      ClaudeUsage
}

type ClaudeStreamConverter struct {
	BlockState      map[int64]*BlockMetadata
	nextOutputIndex int64

	statefulMeta   statefulData
	CompletedEvent []byte
}

func NewStreamConverter() *ClaudeStreamConverter {
	return &ClaudeStreamConverter{
		BlockState: make(map[int64]*BlockMetadata),
	}
}

func (c *ClaudeStreamConverter) doubleCheck(index int64) error {
	if _, exists := c.BlockState[index]; exists {
		return fmt.Errorf("block %d already exists", index)
	}
	return nil
}

func (c *ClaudeStreamConverter) missingCheck(index int64) error {
	if _, exists := c.BlockState[index]; !exists {
		return fmt.Errorf("block %d does not exist", index)
	}
	return nil
}

func (c *ClaudeStreamConverter) obtainNextOutputIndex() int64 {
	newIndex := c.nextOutputIndex
	c.nextOutputIndex++
	return newIndex
}

func (c *ClaudeStreamConverter) transform(line []byte) ([]byte, bool, error) {
	routeData, err := sse.ParseSSEEvent[EventRouteData](line)
	if err != nil {
		return nil, false, fmt.Errorf("claude_stream: routeData parse failed: %w", err)
	}

	switch routeData.Type {
	case "error":
		return claudeError(line)

	case "ping":
		return nil, false, nil

	case "message_start":
		return c.messageStart(line)

	case "content_block_start":
		startRouteData, err := sse.ParseSSEEvent[ContentBlockStart](line)
		if err != nil {
			return nil, false, fmt.Errorf("claude_stream: contentBlockStart parse failed: %w", err)
		}

		if err = c.doubleCheck(startRouteData.Index); err != nil {
			return nil, false, err
		}

		// start 二级路由 开始
		switch startRouteData.ContentBlock.Type {
		// Claude Thinking Block 与 Responses Reasoning Item 采用一对一映射。
		// OpenAI 原生响应可能在带 Summary 的 Reasoning Item 之前，
		// 额外产生一组独立的 output_item.added / output_item.done 事件。
		//
		// 此处有意不构造该额外 Reasoning Item，仅补全当前 Block 对应的
		// Item 及 Summary 生命周期事件。
		// Gemini Converter 已采用相同策略，并通过 LibreChat 回归测试。
		// LibreChat 内置使用官方OpenAI JS SDK
		case "thinking":
			itemId := buildHexID("rs_")
			nextIndex := c.obtainNextOutputIndex()
			c.BlockState[startRouteData.Index] = &BlockMetadata{
				outputIndex: nextIndex,
				blockType:   BlockThinking,
				itemID:      itemId,
			}
			return ContentBlockThinking{
				ItemId: itemId,
				Index:  nextIndex,
			}.ClaudeTo()

		case "text":
			itemId := buildHexID("msg_")
			nextIndex := c.obtainNextOutputIndex()

			c.BlockState[startRouteData.Index] = &BlockMetadata{
				outputIndex: nextIndex,
				blockType:   BlockText,
				itemID:      itemId,
			}

			return ContentBlockTextStart{
				Index:  nextIndex,
				ItemId: itemId,
			}.ClaudeTo()

		case "tool_use":
			itemId := buildHexID("fc_")
			nextIndex := c.obtainNextOutputIndex()

			toolBlock, err := sse.ParseSSEEvent[ContentBlockToolUse](line)
			if err != nil {
				return nil, false, fmt.Errorf("claude_stream: tool_use parse failed: %w", err)
			}
			toolBlock.ItemId = itemId
			toolBlock.Index = nextIndex

			c.BlockState[startRouteData.Index] = &BlockMetadata{
				outputIndex: nextIndex,
				blockType:   BlockToolUse,
				itemID:      itemId,
				initialArgs: toolBlock.ContentBlock.Input,
				callID:      toolBlock.ContentBlock.ID,
				Name:        toolBlock.ContentBlock.Name,
			}

			return toolBlock.ClaudeTo()

		default:
			return nil, false, fmt.Errorf(
				"claude_stream: unsupported content block type: %s",
				startRouteData.ContentBlock.Type,
			)
		}

	case "content_block_delta":
		deltaRoute, err := sse.ParseSSEEvent[ContentBlockDelta](line)
		if err != nil {
			return nil, false, fmt.Errorf("claude_stream: contentBlockDelta parse failed: %w", err)
		}

		if err := c.missingCheck(deltaRoute.Index); err != nil {
			return nil, false, err
		}

		switch deltaRoute.Delta.Type {
		case "thinking_delta":
			return c.deltaConv[*ContentDeltaThinking](line, deltaRoute.Index)

		case "text_delta":
			return c.deltaConv[*ContentDeltaText](line, deltaRoute.Index)

		case "input_json_delta":
			return c.deltaConv[*ContentDeltaTool](line, deltaRoute.Index)

		case "signature_delta":
			return c.deltaConv[*ContentDeltaSignature](line, deltaRoute.Index)

		default:
			return nil, false, fmt.Errorf(
				"claude_stream: unsupported content_block_delta block type: %s",
				deltaRoute.Delta.Type)
		}

	case "content_block_stop":
		stopSchema, err := sse.ParseSSEEvent[ContentBlockStop](line)
		if err != nil {
			return nil, false, fmt.Errorf("claude_stream: contentBlockStop parse failed: %w", err)
		}

		state, ok := c.BlockState[stopSchema.Index]
		if !ok {
			return nil, false, fmt.Errorf("claude_stream: content block stop schema not found")
		}

		defer delete(c.BlockState, stopSchema.Index)

		switch state.blockType {
		case BlockThinking:
			return thinkingStop(state)

		case BlockText:
			return textStop(state)

		case BlockToolUse:
			return toolStop(state)

		default:
			return nil, false, fmt.Errorf(
				"claude_stream: unsupported content block stop type: %s",
				state.blockType,
			)
		}

	//	claude 与Gemini 同样无completed事件，且usage等信息暴露于message_stop之前
	// 此处仅收集，并不发放
	case "message_delta":
		return c.buildCompletedEvent(line)

	case "message_stop":
		if len(c.BlockState) != 0 {
			return nil, false, fmt.Errorf(
				"claude_stream: message_stop received with %d unfinished blocks",
				len(c.BlockState),
			)
		}

		if len(c.CompletedEvent) == 0 {
			return nil, false, fmt.Errorf("claude_stream: message_stop received without a terminal response event")
		}
		return c.CompletedEvent, true, nil

	default:
		return nil, false, fmt.Errorf(
			"claude_stream: unsupported event type: %q",
			routeData.Type,
		)

	}

}

func (c *ClaudeStreamConverter) ConvertRun(line []byte) ([]byte, bool, error) {
	if !bytes.HasPrefix(line, []byte("data:")) {
		return line, false, nil
	}

	return c.transform(line)
}
