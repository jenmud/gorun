package llm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/internal/envvars"
	"github.com/jupiterrider/ffi"
)

// Engine runs a GGUF model in-process. It loads llama.cpp and the model on its first Chat, and
// holds them until Close. llama.cpp's state is global, so a program has one Engine at a time.
type Engine struct {
	Dir string // where the libraries and models are kept
	// Model is a GGUF path or https URL; "" is DefaultModel. Set it before the first Chat, and
	// change it afterwards with Use.
	Model    string
	Progress io.Writer // downloads and loading report here when set
	Verbose  bool      // let llama.cpp log to stderr

	mu      sync.Mutex
	started bool // llama.cpp is loaded and started
	loaded  bool // the model is loaded

	statsMu sync.Mutex // guards stats, which Stats reads without waiting for e.mu
	cpu     string     // why the model must run on the CPU; "" lets it use a GPU, see SetCPU
	stats   Stats
	model   llama.Model
	lctx    llama.Context
	vocab   llama.Vocab
	tmpl    string
	sampler llama.Sampler
}

var _ gorun.Engine = (*Engine)(nil)

const (
	defaultContext = 16384 // tokens: the prompt, its context and the reply; GORUN_LLM_CONTEXT changes it
	minContext     = 4096
	maxReply       = 1500 // tokens; a few tasks rarely need more
	batchSize      = 2048 // the most tokens llama.cpp decodes at once
	promptChunk    = 512  // prompt tokens decoded between checks for a cancelled request
	gpuAll         = 999  // GPU layers to ask for: every one
)

// contextSize is the context in tokens: GORUN_LLM_CONTEXT, else defaultContext. Each token of it
// takes about 150 KB of memory, on the GPU when the model runs there.
func contextSize() int {
	n, err := strconv.Atoi(envvars.Get("GORUN_LLM_CONTEXT"))
	if err != nil || n <= 0 {
		return defaultContext
	}
	return max(n, minContext)
}

func (e *Engine) load(ctx context.Context) error {
	if e.loaded {
		return nil
	}
	// checked before anything is downloaded, so a missing libffi doesn't cost a 2.5 GB download
	if err := ffi.Ready(); err != nil {
		return fmt.Errorf("the built-in model needs the libffi 8 library, which this machine lacks: "+
			"install it (apt install libffi8 on Debian 12 or Ubuntu 22.04 and newer, dnf install libffi, "+
			"apk add libffi), or set GORUN_LLM_URL to use a model server: %w", err)
	}
	libs, err := libraries(ctx, e.Dir, e.Progress)
	if err != nil {
		return err
	}
	file, err := model(ctx, e.Dir, e.Model, e.Progress)
	if err != nil {
		return err
	}
	// llama.cpp is loaded and started once a process, even when the model then fails to load
	if !e.started {
		if err := llama.Load(libs); err != nil {
			return fmt.Errorf("load llama.cpp from %s: %w", libs, err)
		}
		if !e.Verbose {
			llama.LogSet(llama.LogSilent())
		}
		if err := llama.Init(); err != nil {
			return fmt.Errorf("start llama.cpp: %w", err)
		}
		e.started = true
	}

	trace := gorun.ChatTraceFrom(ctx)
	trace.Statusf("Loading the model; it stays loaded for the next question")
	start := time.Now()
	gpuLayers, cpuReason := int32(gpuAll), ""
	cpuOnly := e.cpuReason()
	switch {
	case cpuOnly != "":
		gpuLayers, cpuReason = 0, cpuOnly
	case !llama.SupportsGpuOffload() || !hasGPU():
		gpuLayers, cpuReason = 0, "llama.cpp found no GPU it can use"
	}
	if err := e.open(file, gpuLayers > 0); err != nil {
		// another program, or another gorun, may hold the GPU's memory; the CPU is slower but has room
		slog.WarnContext(ctx, "the model doesn't fit on the GPU; using the CPU", "error", err)
		trace.Statusf("Not enough GPU memory free, perhaps another program is using it. Loading the model on the CPU instead, which is slower")
		if cerr := e.open(file, false); cerr != nil {
			return fmt.Errorf("%w; on the CPU too: %v", err, cerr)
		}
		gpuLayers, cpuReason = 0, "the GPU didn't have enough memory free when it loaded"
	}
	took := time.Since(start)
	e.vocab = llama.ModelGetVocab(e.model)
	e.tmpl = llama.ModelChatTemplate(e.model, "")
	if e.tmpl == "" {
		e.tmpl = "chatml"
	}
	sp := llama.DefaultSamplerParams()
	sp.Temp = 0.2
	e.sampler = llama.NewSampler(e.model, []llama.SamplerType{llama.SamplerTypeTopK, llama.SamplerTypeTopP, llama.SamplerTypeTemperature}, sp)
	e.loaded = true
	e.noteLoaded(gpuLayers, cpuReason, took)
	return nil
}

// open loads the model from file and makes its context, on the GPU when gpu is set and one is
// found, or else on the CPU. When either step fails, what it loaded is freed, so a retry starts
// with the memory it needs.
func (e *Engine) open(file string, gpu bool) error {
	params := llama.ModelDefaultParams()
	params.NGpuLayers = 0
	if gpu {
		params.NGpuLayers = gpuAll
	}
	m, err := llama.ModelLoadFromFile(file, params)
	if err != nil || m == 0 {
		return fmt.Errorf("load model %s: %w", filepath.Base(file), errors.Join(err, errors.New("llama.cpp couldn't load it: there isn't enough memory free, or it isn't a GGUF model")))
	}
	cp := llama.ContextDefaultParams()
	cp.NCtx = uint32(contextSize())
	cp.NBatch = batchSize
	if !gpu { // keep the cache and the work off the GPU too
		cp.Offload_kqv, cp.OpOffload = 0, 0
	}
	lctx, err := llama.InitFromModel(m, cp)
	if err != nil {
		_ = llama.ModelFree(m)
		return fmt.Errorf("start the model: %w; there isn't enough memory free for it", err)
	}
	e.model, e.lctx = m, lctx
	return nil
}

// Chat formats messages with the model's chat template and returns its reply.
func (e *Engine) Chat(ctx context.Context, messages []gorun.ChatMessage) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.load(ctx); err != nil {
		return "", err
	}

	chat := make([]llama.ChatMessage, len(messages))
	for i, m := range messages {
		chat[i] = llama.NewChatMessage(m.Role, m.Content)
	}
	prompt, err := e.format(chat)
	if err != nil {
		return "", err
	}
	// each call starts from an empty context: the whole conversation is in the prompt
	mem, err := llama.GetMemory(e.lctx)
	if err != nil {
		return "", err
	}
	if err := llama.MemoryClear(mem, true); err != nil {
		return "", err
	}

	tokens := llama.Tokenize(e.vocab, prompt, true, true)
	if n := contextSize(); len(tokens)+maxReply > n {
		return "", fmt.Errorf("%w: the prompt is %d tokens and the reply needs %d, more than the model's %d; set GORUN_LLM_CONTEXT higher",
			gorun.ErrPromptTooLong, len(tokens), maxReply, n)
	}
	trace := gorun.ChatTraceFrom(ctx)
	trace.Statusf("Reading the question, with your Gorunfile and runs (%d tokens)", len(tokens))
	answer := AnswerStats{PromptTokens: len(tokens)}
	readStart := time.Now()
	// the prompt goes in batch-sized pieces: llama.cpp aborts the process on a bigger one
	for start := 0; start < len(tokens); start += promptChunk {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if _, err := llama.Decode(e.lctx, llama.BatchGetOne(tokens[start:min(start+promptChunk, len(tokens))])); err != nil {
			return "", fmt.Errorf("decode: %w", err)
		}
	}
	answer.Reading = time.Since(readStart)
	trace.Statusf("Writing the reply")
	writeStart := time.Now()
	defer func() {
		answer.Writing = time.Since(writeStart)
		e.noteAnswer(answer)
	}()
	var reply []byte
	sent := 0 // bytes of reply already given to the trace
	buf := make([]byte, 256)
	for range maxReply {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		token := llama.SamplerSample(e.sampler, e.lctx, -1)
		if llama.VocabIsEOG(e.vocab, token) {
			break
		}
		n := llama.TokenToPiece(e.vocab, token, buf, 0, false)
		if n < 0 { // the piece needs -n bytes
			buf = make([]byte, -n)
			n = llama.TokenToPiece(e.vocab, token, buf, 0, false)
		}
		reply = append(reply, buf[:max(n, 0)]...)
		answer.ReplyTokens++
		if end := wholeRunes(reply); end > sent {
			trace.Piece(string(reply[sent:end]))
			sent = end
		}
		if _, err := llama.Decode(e.lctx, llama.BatchGetOne([]llama.Token{token})); err != nil {
			return "", fmt.Errorf("decode: %w", err)
		}
	}
	return string(reply), nil
}

// format applies the chat template, growing the buffer when the first one is too small.
func (e *Engine) format(chat []llama.ChatMessage) (string, error) {
	buf := make([]byte, 16<<10)
	n := llama.ChatApplyTemplate(e.tmpl, chat, true, buf)
	if int(n) > len(buf) {
		buf = make([]byte, n)
		n = llama.ChatApplyTemplate(e.tmpl, chat, true, buf)
	}
	if n < 0 || int(n) > len(buf) {
		return "", fmt.Errorf("the model's chat template %q isn't one llama.cpp knows", e.tmpl)
	}
	return string(buf[:n]), nil
}

// Load loads the model now, rather than on the next Chat.
func (e *Engine) Load(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.load(ctx)
}

// Unload frees the model's memory, keeping llama.cpp, so the next Chat loads the model again.
func (e *Engine) Unload() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.unload()
}

// Use switches to model, a GGUF path or "" for DefaultModel, freeing the one loaded now. The
// next Chat, or Load, loads it.
func (e *Engine) Use(model string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.unload()
	e.statsMu.Lock()
	e.Model = model // Stats reads it under statsMu
	e.statsMu.Unlock()
}

// unload frees the model, its context and sampler. e.mu is held.
func (e *Engine) unload() {
	if !e.loaded {
		return
	}
	llama.SamplerFree(e.sampler)
	_ = llama.Free(e.lctx)
	_ = llama.ModelFree(e.model)
	e.loaded = false
	e.statsMu.Lock()
	e.stats = Stats{Answers: e.stats.Answers}
	e.statsMu.Unlock()
}

// SetCPU makes the model run on the CPU only when reason is set, saying why, and on a GPU when it
// is empty. A loaded model is unloaded, so the next question loads it the new way; a question
// being answered finishes first.
func (e *Engine) SetCPU(reason string) {
	e.statsMu.Lock()
	changed := e.cpu != reason
	e.cpu = reason
	e.statsMu.Unlock()
	if changed {
		go e.Close()
	}
}

// cpuReason is the reason the model runs on the CPU only, or "".
func (e *Engine) cpuReason() string {
	e.statsMu.Lock()
	defer e.statsMu.Unlock()
	return e.cpu
}

// Close frees the model and llama.cpp.
func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.started {
		return
	}
	e.unload()
	llama.Close()
	e.started = false
	e.statsMu.Lock()
	e.stats = Stats{}
	e.statsMu.Unlock()
}

// wholeRunes is the length of b without a UTF-8 character it ends partway through, which a token
// can do; the rest of the character comes with the next one.
func wholeRunes(b []byte) int {
	for k := 1; k <= min(utf8.UTFMax-1, len(b)); k++ {
		if i := len(b) - k; utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return i
			}
			break
		}
	}
	return len(b)
}
