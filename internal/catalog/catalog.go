// Package catalog is the list of every finding Fineprint can report, with the
// plain-language explanation shown by `fineprint explain <id>`. Finding IDs
// are stable: they appear in issue blocks, SARIF output and known-issue
// records, so an ID is never reused for a different meaning.
package catalog

import (
	"sort"
	"sync"
)

// Entry explains one finding.
type Entry struct {
	ID    string
	Check string
	Title string
	// What happens, in plain words.
	What string
	// Why it matters.
	Why string
	// How to fix it, beyond what the finding's own fix says.
	Fix string
	// Limits: what this check does not prove.
	Limits string
}

var entries = []Entry{
	{
		ID: "exposure-01", Check: "exposure", Title: "A local AI server is reachable from your network",
		What:   "The runtime listens on an address other than 127.0.0.1 or ::1, so any device that can reach this computer (same Wi-Fi, VPN, container network, or the internet if a router forwards the port) can send it requests.",
		Why:    "Local runtimes such as Ollama, llama-server, LM Studio and vLLM have no login by default. Anyone who can reach the port can run prompts on your hardware, read which models you have, and on Ollama pull or delete models.",
		Fix:    "Bind the server to 127.0.0.1. For Ollama set OLLAMA_HOST=127.0.0.1 for the service and restart it (`fineprint fix` can do this). For llama-server use --host 127.0.0.1; for vLLM use --host 127.0.0.1 and --api-key; in LM Studio turn off \"Serve on Local Network\". If other machines need access, put it behind a reverse proxy with authentication or an SSH tunnel.",
		Limits: "Fineprint sees the listening address, not your firewall. A firewall may already block the port; `fineprint check --outside` (planned) will test reachability from outside.",
	},
	{
		ID: "exposure-02", Check: "exposure", Title: "The llama.cpp RPC server is reachable from your network",
		What:   "rpc-server (ggml-rpc) is listening on a non-loopback address.",
		Why:    "The RPC protocol has no authentication or encryption, and several 2026 advisories describe memory corruption in it, some with no fixed build. Anyone who can reach the port can send it tensors and commands.",
		Fix:    "Run rpc-server on 127.0.0.1 (its default) and connect remote workers through an SSH tunnel or a private network you control, or allow the port only from your worker machines in the firewall.",
		Limits: "The firewall is not checked.",
	},
	{
		ID: "exposure-03", Check: "exposure", Title: "MCP Inspector is reachable from your network",
		What: "The MCP Inspector proxy listens on a non-loopback address.",
		Why:  "The Inspector proxy can start local MCP servers on request. Reachable from the network, it lets other devices start programs on this computer.",
		Fix:  "Run the Inspector bound to localhost (its default) and keep its session token on.",
	},
	{
		ID: "exposure-04", Check: "router", Title: "Your router forwards an internet port to a local AI server",
		What:   "The router has a port forward (often created automatically through UPnP) that sends traffic from the internet to a port a local AI server uses on this computer.",
		Why:    "Combined with a server listening on the network, anyone on the internet can use the server. Scanners look for these ports constantly.",
		Fix:    "Delete the forward in the router's admin page, and turn off UPnP in the router or in the app that created it. Keep the server bound to 127.0.0.1.",
		Limits: "Only routers that answer UPnP queries can be checked, and only with --router. Forwards set up by hand on routers without UPnP are not visible.",
	},
	{
		ID: "router-ok", Check: "router", Title: "The router forwards no internet port to a local AI server",
		What: "Fineprint asked the router (UPnP) for its port forwards; none reaches an AI server on this computer.",
	},
	{
		ID: "exposure-ok", Check: "exposure", Title: "Local AI servers only accept local connections",
		What: "Every runtime Fineprint found listens only on loopback addresses.",
	},
	{
		ID: "web-01", Check: "websites", Title: "Any website you open can use your local AI",
		What:   "The server tells web browsers that pages from every website may talk to it (its CORS setting allows all origins). Fineprint asked it the way a page on a made-up website would, and it said yes.",
		Why:    "A page you visit could send prompts to your models, read the answers, list your models and keep your GPU busy, while the server still listens only on this computer. Being on 127.0.0.1 does not stop it: the browser is on this computer too.",
		Fix:    "Allow only pages on this computer. For Ollama, remove the * from OLLAMA_ORIGINS (`fineprint fix` can do this). For llama-server, add --cors-origins localhost, or --api-key. In LM Studio, turn off \"Enable CORS\" in the server settings. If one web app needs access, allow that one address instead of all of them.",
		Limits: "Some browsers now ask you before a website may reach programs on this computer. Fineprint checks the server, not your browser.",
	},
	{
		ID: "web-ok", Check: "websites", Title: "Other websites cannot read answers from your local AI",
		What: "Fineprint asked each server the way a page on a made-up website would, and none of them allowed it to read the answer.",
	},
	{
		ID: "trunc-01", Check: "truncation", Title: "Long prompts are cut short",
		What:   "The context window the server uses is smaller than the one the model was trained for. Prompts longer than the window are silently truncated: the server drops the oldest part (usually your document or the start of the conversation) and answers anyway.",
		Why:    "This is the most common reason people think a model \"forgets\" long documents or ignores instructions given early. Nothing in the reply says it happened.",
		Fix:    "Raise the context size: OLLAMA_CONTEXT_LENGTH (or num_ctx per model) for Ollama, -c for llama-server, the context slider in LM Studio. More context uses more memory. For Ollama, Fineprint works out what fits on your GPU before it suggests a number, and stores the context in 8 bits when that is what makes it fit. Ollama's documentation says this has a very small loss in precision.",
		Limits: "Without --deep, Fineprint reads the setting; with --deep it sends a long prompt with a marker near the start and checks that the model can still see it.",
	},
	{
		ID: "trunc-02", Check: "truncation", Title: "Long prompts are cut short (confirmed)",
		What: "Fineprint sent a long prompt with a marker near the start. The server reported reading fewer tokens than were sent, and the model could not repeat the marker.",
		Why:  "Confirmed end to end on the live server, so this is what your apps experience.",
		Fix:  "See trunc-01.",
	},
	{
		ID: "trunc-03", Check: "truncation", Title: "Ollama is set to a small context",
		What:   "OLLAMA_CONTEXT_LENGTH is set to a small number, or to something that is not a number. No model is loaded, so Fineprint read the setting instead of asking the server.",
		Why:    "Every model Ollama loads gets this context, and longer prompts lose their beginning without any error.",
		Fix:    "Raise the value (`fineprint fix` can do this), then restart Ollama.",
		Limits: "A model can override the setting with num_ctx. On Linux, Fineprint reads Environment= lines of the ollama service, not files named by EnvironmentFile=.",
	},
	{
		ID: "trunc-ok", Check: "truncation", Title: "The context window matches the model",
		What: "The server's context size is large enough for the model's trained context, or was confirmed with a long-prompt test.",
	},
	{
		ID: "spill-01", Check: "spill", Title: "The model runs partly on the CPU",
		What:   "Part of the loaded model is in system memory instead of GPU memory, so those layers run on the CPU.",
		Why:    "A model that spills to the CPU is often several times slower than one that fits. People read this as \"open models are slow\" when the cause is the fit.",
		Fix:    "Store the context in 8 bits, shorten the context, or use a smaller version of the model. Fineprint works out which of these is the smallest change that puts the whole model back on the GPU. Closing other programs that use the GPU also helps.",
		Limits: "The numbers are estimates from the model's own sizes. Load the model again after the fix, and Fineprint shows what it really uses.",
	},
	{
		ID: "spill-02", Check: "spill", Title: "The last model Ollama loaded ran partly on the CPU",
		What:   "No model is loaded now, so Fineprint read the end of Ollama's own log. It says that some or all layers of the last model stayed on the CPU, or that Ollama found no usable GPU.",
		Why:    "It will probably happen again the next time you load the model.",
		Fix:    "See spill-01. If Ollama found no GPU at all, update the GPU driver and restart Ollama.",
		Limits: "A log describes the past. Load the model and run Fineprint again to confirm. The Ollama service on Linux logs to the journal, which Fineprint does not read.",
	},
	{
		ID: "spill-ok", Check: "spill", Title: "Loaded models fit in GPU memory",
	},
	{
		ID: "fit-01", Check: "fit", Title: "A model does not fit in this computer's memory",
		What:   "The model file, its context cache and a fixed overhead add up to more than the memory available for models: GPU memory, about three quarters of unified memory on Apple silicon, or system memory when there is no usable GPU.",
		Why:    "A model that does not fit runs partly on the CPU, swaps to disk or fails to load. This finding tells you before you load it.",
		Fix:    "Use a smaller quantization or model, or a smaller context. `--context N` repeats the estimate for the context you need.",
		Limits: "An estimate from the file header, for a 16-bit cache and one conversation. Quantized caches need less; several parallel requests need more. Mixture-of-experts models can run well with some layers in system memory.",
	},
	{
		ID: "fit-ok", Check: "fit", Title: "Models on disk fit in this computer's memory",
		What: "By Fineprint's estimate, every model it could read fits, at a context of 8,192 tokens or the one given with --context.",
	},
	{
		ID: "drv-01", Check: "drivers", Title: "The NVIDIA driver is too old for current AI runtimes",
		What:   "The installed NVIDIA driver is older than the oldest one CUDA 12 supports.",
		Why:    "Most local runtimes ship CUDA 12 builds. With an older driver they fall back to the CPU, often with only a line in a log.",
		Fix:    "Install the current driver for your GPU and restart the computer. Fineprint never installs drivers.",
		Limits: "Runtimes built for CUDA 11, or that use Vulkan, can work with older drivers.",
	},
	{
		ID: "drv-02", Check: "drivers", Title: "This computer has an NVIDIA GPU, but its driver does not answer",
		What:   "Linux lists an NVIDIA display device, but the driver's own tool, nvidia-smi, is missing or failed.",
		Why:    "Without the driver, local AI runtimes cannot use the GPU through CUDA and run on the CPU.",
		Fix:    "Install the NVIDIA driver from your distribution and restart. After a kernel update, the driver may need to be rebuilt.",
		Limits: "Runtimes that use Vulkan can work with the open-source driver.",
	},
	{
		ID: "drv-ok", Check: "drivers", Title: "The NVIDIA driver is new enough for current AI runtimes",
	},
	{
		ID: "adv-01", Check: "advisories", Title: "Affected by a security advisory with no fix",
		What:   "A published advisory applies to this runtime, the conditions that make it exploitable are present on this machine, and no fixed release exists yet.",
		Why:    "There is nothing to upgrade to, so the mitigation (usually binding to loopback or turning a feature off) is the only protection.",
		Fix:    "Apply the mitigation shown with the finding.",
		Limits: "Fineprint reports advisories only when their preconditions are present. Version ranges come from the advisory; builds outside the listed range may still contain the bug when the advisory says so.",
	},
	{
		ID: "adv-02", Check: "advisories", Title: "Affected by a security advisory (newer version available)",
		What:   "A published advisory applies to this runtime version and its preconditions are present. Newer versions are fixed, or are not listed as affected.",
		Fix:    "Upgrade to the version shown, then re-run fineprint.",
		Limits: "When an advisory names no fixed version and only the last affected one, a newer version may still have the problem. Keep the mitigation shown with the finding.",
	},
	{
		ID: "adv-ok", Check: "advisories", Title: "Known advisories do not apply",
		What: "Advisories exist for this runtime, but the conditions that make them exploitable are not present (for example the feature is off or the server only listens on loopback), or the installed version is outside the affected range.",
	},
	{
		ID: "cloud-01", Check: "cloud", Title: "Some Ollama models do not run on this computer",
		What:   "Ollama lists these models next to your own, but they run on another company's servers. When you use one, your prompt and any documents in it are sent there.",
		Why:    "They look and work like local models, so it is easy to send something private without noticing.",
		Fix:    "If you want them, keep them: run `fineprint ignore cloud-01`. If everything should stay on this computer, turn off Ollama's cloud features (`fineprint fix cloud-01`, or the Cloud switch in the Ollama app's settings). This also turns off Ollama's web search.",
		Limits: "Only Ollama marks such models. Other apps that you connect to a hosted service are not checked.",
	},
	{
		ID: "cloud-ok", Check: "cloud", Title: "Every Ollama model runs on this computer",
		What: "No model in Ollama's list runs on another computer, or Ollama's cloud features are turned off.",
	},
	{
		ID: "log-01", Check: "promptlog", Title: "Ollama saves every prompt to disk",
		What:   "OLLAMA_DEBUG_LOG_REQUESTS is on. Ollama writes the full text of each request, including your prompts and documents, to a temporary folder.",
		Why:    "It is meant for finding faults and is easy to forget. The files are plain text and add up.",
		Fix:    "Turn it off (`fineprint fix` can do this) and restart Ollama. Then delete the folders named ollama-request-logs-* in your temporary folder.",
		Limits: "Fineprint reads the setting. It does not open or delete the saved files.",
	},
	{
		ID: "prov-01", Check: "provenance", Title: "A model file has extra data after its last tensor",
		What:   "The GGUF file is longer than its own header says. The extra bytes are not part of the model.",
		Why:    "Legitimate converters do not write data after the last tensor. Extra bytes can be a broken download, but this is also a place where unexpected content can be hidden.",
		Fix:    "Delete the file and download it again from the original publisher. Compare its hash with the one on the model page (`fineprint check --verify-sources`).",
		Limits: "Fineprint reports only \"matches source\", \"differs from source\" or \"unknown source\". It never calls a file safe.",
	},
	{
		ID: "prov-02", Check: "provenance", Title: "A model's chat template contains unusual content",
		What:   "The chat template embedded in the GGUF file contains patterns that ordinary templates do not: links, encoded blobs, or rules that change the conversation when a particular phrase appears.",
		Why:    "The chat template runs on every request and decides what the model actually sees. A modified template can insert instructions you never wrote.",
		Fix:    "Compare the template with the original model's template (`fineprint check --verify-sources`) and prefer files from the original publisher.",
		Limits: "Heuristic. A finding means \"look at this\", not \"malicious\"; a clean result does not mean \"safe\".",
	},
	{
		ID: "prov-03", Check: "provenance", Title: "A model file differs from its source",
		What: "The file's SHA-256 does not match the hash the source repository publishes for that file.",
		Fix:  "Download the file again from the source repository.",
	},
	{
		ID: "prov-04", Check: "provenance", Title: "A model's chat template differs from the original model's",
		What: "The template embedded in the GGUF is not the same as the template published with the original (unquantized) model.",
		Why:  "Many converted files carry fixed or simplified templates, so a difference is common and often harmless, but it is also the most frequent cause of broken tool calls and odd formatting.",
		Fix:  "If tool calls or formatting misbehave, use a file whose template matches the original, or pass the original template to the runtime (for example --chat-template-file for llama-server).",
	},
	{
		ID: "prov-05", Check: "provenance", Title: "A chat model has no chat template",
		What:   "The name says the model is made for conversations (for example \"instruct\" or \"it\"), but the GGUF file has no chat template.",
		Why:    "Without a template the runtime guesses how to mark who is speaking. Answers can ramble, ignore the system prompt or break tool calls.",
		Fix:    "Download a build that includes the template, or pass the original model's template to the runtime (for example --chat-template-file for llama-server).",
		Limits: "Based on the name. Not reported for Ollama models, because Ollama stores templates outside the model file.",
	},
	{
		ID: "prov-ok", Check: "provenance", Title: "Model files are well formed",
		What: "Model headers parse, there is no data after the last tensor, and templates show no unusual patterns. With --verify-sources, files and templates also match their source.",
	},
	{
		ID: "disk-01", Check: "disk", Title: "The same model is stored more than once",
		What:   "Two or more model files have the same size and the same content at the start and the end. Links to one file are not counted, because they take no extra space.",
		Why:    "Copies waste many gigabytes, and it becomes unclear which one an app loads.",
		Fix:    "`fineprint fix` compares the files in full and then stores them once. Every app keeps finding its model at the same place. It needs both files on one disk, and a file system that can share data (or allows links). You can also remove the model in the app you use least.",
		Limits: "By default only the first and last megabyte are compared; `--verify-sources` compares whole files. Files under 64 MB are ignored, and so are copies that differ only in metadata.",
	},
	{
		ID: "disk-ok", Check: "disk", Title: "No model is stored twice",
	},
	{
		ID: "secret-01", Check: "secrets", Title: "An API key is stored in plain text in an MCP config",
		What: "An MCP client configuration file contains a key or token in its environment, arguments or headers.",
		Why:  "Every program you run as your user can read these files, and they are easy to share by accident (screenshots, dotfile repos, bug reports).",
		Fix:  "Move the key to your OS keychain or a secret manager and reference it from the environment, then make a new key at the provider and turn off the old one, since it may already have been copied.",
	},
	{
		ID: "secret-02", Check: "secrets", Title: "An API key is saved in your shell history",
		What: "A key was typed or pasted on the command line and the shell saved it to its history file. Terminal on macOS also keeps a copy for each window.",
		Fix:  "First make a new key at the provider and turn off the old one, because someone may have copied it. Then `fineprint fix` replaces the key in the history file with a marker. The backup for undo still holds the old key; `fineprint forget --keys` deletes that backup.",
	},
	{
		ID: "secret-03", Check: "secrets", Title: "An API key is stored in a .env file in your home folder",
		What: "A .env file in your home folder holds a key in plain text.",
		Fix:  "Prefer your OS keychain or a secret manager, and make sure the file is readable only by you (chmod 600).",
	},
	{
		ID: "secret-04", Check: "secrets", Title: "Other users of this computer can open files with your API keys",
		What:   "The file permissions let other accounts on this computer read files in which Fineprint found keys.",
		Why:    "Another person, or a program that runs under another account, can copy the keys.",
		Fix:    "Make the files private (`fineprint fix` can do this; the command is chmod 600). Moving the keys out of the files is better still.",
		Limits: "Permissions of the folders above the file can also block access. Fineprint looks only at the file. On Windows this is not checked.",
	},
	{
		ID: "secret-ok", Check: "secrets", Title: "No plain-text API keys found",
		What:   "MCP configs, shell history and ~/.env were scanned with provider-specific patterns.",
		Limits: "Only well-known key formats are detected.",
	},
	{
		ID: "mcp-01", Check: "mcp", Title: "An MCP server's configuration changed",
		What: "The command, arguments, URL or the names of environment variables of an MCP server differ from the first time Fineprint saw it.",
		Why:  "Most changes are updates you made. An unexpected change can mean a tool now runs a different program than the one you approved.",
		Fix:  "If you made the change, accept it with `fineprint fix mcp-01` (or `fineprint pins accept` for all of them). If not, check the config file and remove the server.",
	},
	{
		ID: "mcp-02", Check: "mcp", Title: "An MCP tool's description changed after you started using it",
		What:   "A tool's name, description or input schema differs from the version Fineprint recorded (trust on first use).",
		Why:    "The model reads tool descriptions as instructions. A description changed after approval (a \"rug pull\") can steer the model without you noticing.",
		Fix:    "Read the new description. Accept it with `fineprint pins accept` if it is expected, or remove the server.",
		Limits: "Pinning follows Trail of Bits' mcp-context-protector approach. It detects change, not intent.",
	},
	{
		ID: "mcp-03", Check: "mcp", Title: "An MCP tool description contains instructions aimed at the model",
		What:   "The description includes phrases such as \"ignore previous instructions\", hidden tags, or requests to keep something from the user.",
		Fix:    "Remove the server unless you trust its author and understand why the text is there.",
		Limits: "Heuristic.",
	},
	{
		ID: "mcp-ok", Check: "mcp", Title: "MCP servers match what you approved",
	},
	{
		ID: "agent-01", Check: "agent", Title: "Tool calls from this endpoint are unreliable",
		What: "Fineprint asked the model to call a simple tool. The reply had no tool call, an unknown tool name, or arguments that are not valid JSON.",
		Why:  "Agent apps depend on tool calls. Broken tool calls usually come from the chat template or the server's tool-call parser, not the model's ability.",
		Fix:  "Update the runtime, check the chat template (`fineprint explain prov-04`), or try a different quantization or endpoint.",
	},
	{
		ID: "agent-ok", Check: "agent", Title: "Agent ready",
		What: "The endpoint returned a valid tool call for a simple tool.",
	},
	{
		ID: "rt-01", Check: "runtimes", Title: "A runtime is running but did not answer",
		What: "Fineprint found the runtime's process or port but its API did not respond, so its checks were skipped.",
		Fix:  "If it uses a custom port, run `fineprint --endpoint http://127.0.0.1:PORT`.",
	},
	{
		ID: "cfg-01", Check: "mcp", Title: "A configuration file could not be read",
		What: "The file exists but is not valid, so the servers in it were not checked.",
	},
}

var byID = func() map[string]Entry {
	m := map[string]Entry{}
	for _, e := range entries {
		m[e.ID] = e
	}
	return m
}()

var (
	extraMu sync.RWMutex
	extra   = map[string]Entry{}
)

// Register adds entries that are not built in, such as the checks of a
// loaded check pack. Built-in IDs cannot be replaced.
func Register(e Entry) {
	if _, ok := byID[e.ID]; ok {
		return
	}
	extraMu.Lock()
	extra[e.ID] = e
	extraMu.Unlock()
}

// Get returns the entry for id: a built-in finding or a registered pack
// check.
func Get(id string) (Entry, bool) {
	if e, ok := byID[id]; ok {
		return e, true
	}
	extraMu.RLock()
	defer extraMu.RUnlock()
	e, ok := extra[id]
	return e, ok
}

// IsBuiltin reports whether id is one of Fineprint's own finding IDs. Only
// these may appear in evidence records.
func IsBuiltin(id string) bool {
	_, ok := byID[id]
	return ok
}

// All returns every entry sorted by ID.
func All() []Entry {
	out := append([]Entry(nil), entries...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
