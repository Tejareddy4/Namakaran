package ai

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	"beeruva/internal/fetch"
	"beeruva/internal/vision"
)

// The model is Qwen3.5 0.8B with its picture reader, both Apache 2.0. It was the best of three small open
// models tested on a 16 GB laptop: about 1.2 GB of memory and 2 to 3 seconds for a photo, without a graphics card.
// ponytail: CPU build only. The Vulkan build was about twice as fast but took 0.8 GB more memory and a minute to start the first time.
const (
	engineTag = "b13689"
	hf        = "https://huggingface.co/unsloth/Qwen3.5-0.8B-GGUF/resolve/6ab461498e2023f6e3c1baea90a8f0fe38ab64d0/"
	modelFile = "Qwen3.5-0.8B-Q4_K_M.gguf"
	eyesFile  = "Qwen3.5-0.8B-mmproj-F16.gguf"

	// For search by what a photo shows, and for people. See the package vision.
	searchDir = "search-1"
	clip      = "https://huggingface.co/Xenova/clip-vit-base-patch32/resolve/6b7c523703ae26e39be4b03774966f8571c7f523/"
	pypi      = "https://files.pythonhosted.org/packages/"
)

type part struct {
	file, url, sha string
	size           int64
	dir            string // the folder inside Dir where it belongs
	pick           string // the download is a zip, and only these files are taken out of it
}

var parts = func() []part {
	list := []part{
		{vision.RuntimeFile, pypi + "6f/ee/a776ccc71ba54de3739c20c7c815d9695c55db1d08e2b3c621452676c23f/onnxruntime-1.32.0-cp313-cp313-win_amd64.whl",
			"c7f9aa98036ba2a47aa041a4a8c6d0a1f7bfe1bde44c131dcd15ce334f2f148d", 16_697_937, searchDir, "onnxruntime.dll"},
		{vision.FindFile, "https://huggingface.co/opencv/face_detection_yunet/resolve/3cc26e7f1014a5ee5d74a42acee58bafc9d0a310/face_detection_yunet_2023mar.onnx",
			"8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4", 232_589, searchDir, ""},
		{vision.FaceFile, "https://huggingface.co/opencv/face_recognition_sface/resolve/3d7082438a6e4551e840c9b2bb60b71e8da4b524/face_recognition_sface_2021dec.onnx",
			"0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79", 38_696_353, searchDir, ""},
		{vision.MergesFile, clip + "merges.txt", "9fd691f7c8039210e0fced15865466c65820d09b63988b0174bfe25de299051a", 524_619, searchDir, ""},
		{vision.WordsFile, clip + "onnx/text_model_quantized.onnx", "73baab855d406190da9faa498cfedf65f15cf309f4cc7385b7b032e6d08e5c3a", 64_504_507, searchDir, ""},
		{vision.EyesFile, clip + "onnx/vision_model_quantized.onnx", "583fd1110a514667812fee7d684952aaf82a99b959760c8d7dca7e0ab9839299", 89_117_001, searchDir, ""},
		{"engine-" + engineTag + ".zip", "https://github.com/ggml-org/llama.cpp/releases/download/" + engineTag + "/llama-" + engineTag + "-bin-win-cpu-x64.zip",
			"31a6fbf02585597785f319d1b2a2a28e23af658fb9e9bd67637d7ce36463ed03", 27_000_000, "", ""},
		{eyesFile, hf + "mmproj-F16.gguf", "56e4c6cfe73b0c82e3e82bc518d7591997e61d81f723fc41a586f4fa69ea2453", 204_987_232, "", ""},
		{modelFile, hf + modelFile, "bd258782e35f7f458f8aced1adc053e6e92e89bc735ba3be89d38a06121dc517", 532_517_120, "", ""},
	}
	// Both engines need Microsoft's C++ runtime. Most computers have it from another program; a fresh one gets its own copy.
	for _, f := range []string{"msvcp140.dll", "msvcp140_1.dll", "vcruntime140.dll", "vcruntime140_1.dll"} {
		if _, err := os.Stat(filepath.Join(os.Getenv("SystemRoot"), "System32", f)); err != nil {
			const url, sha, pick = pypi + "57/99/0571bb13baed5596b7b941254a51ed1bb70fa81e6f8d2bac25b104a84aa3/msvc_runtime-14.51.36231-cp314-cp314-win_amd64.whl",
				"55a017355394fa78f87dbab6967cf2131398671ca0a77f8c97dadfc6c6f3de38", "msvcp140.dll msvcp140_1.dll vcruntime140.dll vcruntime140_1.dll"
			return append(list, part{"vcruntime140_1.dll", url, sha, 2_110_765, searchDir, pick}, part{"vcruntime140_1.dll", url, sha, 2_110_765, "engine-" + engineTag, pick})
		}
	}
	return list
}()

func (e *Engine) engineDir() string { return filepath.Join(e.Dir, "engine-"+engineTag) }

// Ready reports whether the model and its engine are on this computer.
func (e *Engine) Ready() bool {
	for _, f := range []string{serverExe(e.engineDir()), filepath.Join(e.Dir, modelFile), filepath.Join(e.Dir, eyesFile)} {
		if _, err := os.Stat(f); err != nil {
			return false
		}
	}
	return true
}

// SearchDir is the folder with the models for photo search.
func (e *Engine) SearchDir() string { return filepath.Join(e.Dir, searchDir) }

// Sees reports whether everything for photo search and people is on this computer.
func (e *Engine) Sees() bool {
	for _, f := range vision.Files {
		if _, err := os.Stat(filepath.Join(e.SearchDir(), f)); err != nil {
			return false
		}
	}
	return true
}

func (e *Engine) has(p part) bool {
	done := filepath.Join(e.Dir, p.dir, p.file)
	if strings.HasSuffix(p.file, ".zip") {
		done = serverExe(e.engineDir())
	}
	_, err := os.Stat(done)
	return err == nil
}

// Need is how many bytes Setup would download now.
func (e *Engine) Need() (n int64) {
	for _, p := range parts {
		if !e.has(p) {
			n += p.size
		}
	}
	return
}

// Setup downloads what is missing of the engines and the models. It uses the internet only when the person asks for it.
// Every file is checked against a fixed checksum. A stopped download carries on where it left off.
func (e *Engine) Setup(ctx context.Context, progress func(got int64)) error {
	var before int64
	for _, p := range parts {
		if e.has(p) {
			continue
		}
		dir := filepath.Join(e.Dir, p.dir)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		dst := filepath.Join(dir, p.file)
		if p.pick != "" {
			dst += ".zip"
		}
		if err := fetch.File(ctx, p.url, p.sha, dst, func(n int64) { progress(before + n) }); err != nil {
			return err
		}
		if strings.HasSuffix(dst, ".zip") {
			err := error(nil)
			if p.pick != "" {
				err = unpack(dst, dir, func(n string) bool { return strings.Contains(" "+p.pick+" ", " "+n+" ") })
			} else {
				err = unpackEngine(dst, e.engineDir())
			}
			if err != nil {
				return err
			}
			os.Remove(dst)
		}
		before += p.size
		progress(before)
	}
	return nil
}

// unpackEngine keeps only what the server needs. It builds the folder under another name first, so a half-finished one is never used.
func unpackEngine(file, dir string) error {
	tmp := dir + ".part"
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	if err := unpack(file, tmp, func(n string) bool {
		return n == "llama-server.exe" || strings.HasSuffix(n, ".dll") || strings.HasPrefix(n, "license")
	}); err != nil {
		return err
	}
	os.RemoveAll(dir)
	return os.Rename(tmp, dir)
}

// unpack takes the wanted files out of a zip.
func unpack(file, dir string, want func(name string) bool) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		n := filepath.Base(filepath.FromSlash(f.Name)) // the base name only, so nothing can land outside the folder
		if f.FileInfo().IsDir() || !want(strings.ToLower(n)) {
			continue
		}
		if err := func() error {
			in, err := f.Open()
			if err != nil {
				return err
			}
			defer in.Close()
			to := filepath.Join(dir, n)
			out, err := os.Create(to + ".part")
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, in); err != nil {
				out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
			return os.Rename(to+".part", to)
		}(); err != nil {
			return err
		}
	}
	return nil
}
