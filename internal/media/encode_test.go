package media

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
)

func samples(t *testing.T, path string) []byte {
	t.Helper()
	data, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-ac", "1", "-ar", "44100", "-f", "s16le", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func toneAt(t *testing.T, data []byte, at float64, hz int) {
	t.Helper()
	start := int(at * 44100)
	var crossings int
	for i := start; i < start+4410; i++ {
		if int16(binary.LittleEndian.Uint16(data[2*i:])) < 0 && int16(binary.LittleEndian.Uint16(data[2*i+2:])) >= 0 {
			crossings++
		}
	}
	if math.Abs(float64(crossings*10-hz)) > 20 {
		t.Fatal(at, hz, crossings)
	}
}
func TestPCMProgress(t *testing.T) {
	dir := t.TempDir()
	path := mediatest.Tone(t, dir, "part.wav", mediatest.ToneOpts{Seconds: 2, Rate: 44100, Channels: 2})
	var updates []Progress
	_, decoded, err := (Tools{}).Encode(t.Context(), []string{path, path}, dir+"/book.m4b", Target{"aac", 128, 44100, 2}, func(p Progress) {
		updates = append(updates, p)
	})
	if err != nil || len(updates) < 5 || decoded[0].Seconds != 2 || decoded[1].Seconds != 2 {
		t.Fatal(decoded, err)
	}
	last := updates[len(updates)-1]
	if last.Seconds != 4 || !last.Finalizing || last.Track != 2 || updates[1].Seconds <= 0 || updates[1].Seconds >= 2 {
		t.Fatal(updates)
	}
}
func TestJoinEncode(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for i, hz := range []int{440, 880, 660} {
		files = append(files, mediatest.Tone(t, dir, []string{"a.mp3", "b.mp3", "c.mp3"}[i], mediatest.ToneOpts{Seconds: 5, Hz: hz, Rate: []int{44100, 44100, 22050}[i], Channels: []int{1, 2, 1}[i]}))
	}
	tools := Tools{}
	enc, err := tools.PickEncoder(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("ABP_EXPECT_ENCODER") != "" && enc != os.Getenv("ABP_EXPECT_ENCODER") {
		t.Fatal(enc)
	}
	dest := dir + "/book.m4b"
	if _, err = tools.JoinEncode(t.Context(), files, dest, Target{enc, 64, 44100, 1}); err != nil {
		t.Fatal(err)
	}
	info, err := tools.Probe(t.Context(), dest)
	if err != nil || info.Channels != 1 {
		t.Fatal(info, err)
	}
	seconds, err := tools.DecodedSeconds(t.Context(), dest)
	if err != nil || math.Abs(seconds-15) > .2 {
		t.Fatal(seconds, err)
	}
	data := samples(t, dest)
	for i, hz := range []int{440, 880, 660} {
		toneAt(t, data, float64(2+i*5), hz)
	}
}
func TestJoinEncodeAwkwardNames(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, name := range []string{"a'b.mp3", "a\\b.mp3", "a\nb.mp3"} {
		files = append(files, mediatest.Tone(t, dir, name, mediatest.ToneOpts{}))
	}
	dest := dir + "/book.m4b"
	tools := Tools{}
	if _, err := tools.JoinEncode(t.Context(), files, dest, Target{"aac", 64, 44100, 1}); err != nil {
		t.Fatal(err)
	}
	if sec, err := tools.DecodedSeconds(t.Context(), dest); err != nil || math.Abs(sec-3) > .2 {
		t.Fatal(sec, err)
	}
}
func packets(t *testing.T, p string) []byte {
	t.Helper()
	b, err := exec.Command("ffmpeg", "-v", "error", "-i", p, "-map", "0:a:0", "-c", "copy", "-f", "adts", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestJoinCopy(t *testing.T) {
	dir := t.TempDir()
	var files []string
	var want []byte
	for i, hz := range []int{440, 880, 660} {
		p := mediatest.Tone(t, dir, []string{"a.m4b", "b.m4b", "c.m4b"}[i], mediatest.ToneOpts{Hz: hz})
		files = append(files, p)
		want = append(want, packets(t, p)...)
	}
	dest := dir + "/book.m4b"
	starts, err := (Tools{}).JoinCopy(t.Context(), files, dest)
	if err != nil || len(starts) != 3 || !bytes.Equal(packets(t, dest), want) {
		t.Fatal(starts, err)
	}
	data := samples(t, dest)
	for i, hz := range []int{440, 880, 660} {
		toneAt(t, data, starts[i]+.03, hz)
		if i > 0 {
			toneAt(t, data, starts[i]-.13, []int{440, 880}[i-1])
		}
	}
}
func TestDecodedSecondsDamaged(t *testing.T) {
	p := mediatest.Tone(t, t.TempDir(), "a.mp3", mediatest.ToneOpts{Seconds: 5})
	b, _ := os.ReadFile(p)
	clear(b[len(b)/3 : len(b)/2])
	os.WriteFile(p, b, 0666)
	if _, err := (Tools{}).DecodedSeconds(t.Context(), p); err == nil {
		t.Fatal("decoded damaged audio")
	}
	result, err := (Tools{}).DecodeSource(t.Context(), p)
	if err != nil || result.Seconds <= 0 || result.Count == 0 || len(result.Messages) == 0 || len(result.Messages) > 5 {
		t.Fatal(result, err)
	}
}
func TestCancelled(t *testing.T) {
	dir := t.TempDir()
	p := mediatest.Tone(t, dir, "a.mp3", mediatest.ToneOpts{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dest := dir + "/book.m4b"
	if _, err := (Tools{}).JoinEncode(ctx, []string{p}, dest, Target{"aac", 64, 44100, 1}); err == nil {
		t.Fatal("cancelled")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
func TestADTSClock(t *testing.T) {
	packet := []byte{0xff, 0xf1, 0x5c, 0x80, 0, 0xff, 0xfd}
	seconds, err := copyPackets(bufio.NewReader(bytes.NewReader(packet)), io.Discard)
	if err != nil || math.Abs(float64(seconds)-2048.0/22050) > 1e-8 {
		t.Fatal(seconds, err)
	}
}
func TestCopyPacketsAcrossRefills(t *testing.T) {
	rates := []int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}
	sizes := []int{7, 31, 255, 256, 1023, 2048, 4095, 4096, 4097, 8191}
	var stream bytes.Buffer
	var want float64
	for i := range 104 {
		for index, rate := range rates {
			for blocks := 1; blocks <= 4; blocks++ {
				size := sizes[(i+index+blocks)%len(sizes)]
				header := []byte{0xff, 0xf1, 0x40 | byte(index<<2), 0x80 | byte(size>>11), byte(size >> 3), byte(size<<5) | 0x1f, 0xfc | byte(blocks-1)}
				stream.Write(header)
				stream.Write(bytes.Repeat([]byte{byte(i + index)}, size-7))
				want += float64(blocks*1024) / float64(rate)
			}
		}
	}
	var copied bytes.Buffer
	seconds, err := copyPackets(bufio.NewReader(bytes.NewReader(stream.Bytes())), &copied)
	if err != nil || math.Abs(seconds-want) > 1e-8 || !bytes.Equal(copied.Bytes(), stream.Bytes()) {
		t.Fatalf("copied %d of %d bytes, got %.9f s, want %.9f s: %v", copied.Len(), stream.Len(), seconds, want, err)
	}
}
func TestCopyPacketsInvalid(t *testing.T) {
	for _, header := range [][]byte{{0, 0xf1, 0x50, 0x80, 0, 0xff, 0xfc}, {0xff, 0xf1, 0x50, 0x80, 0, 0xdf, 0xfc}, {0xff, 0xf1, 0x74, 0x80, 0, 0xff, 0xfc}, {0xff, 0xf1, 0x78, 0x80, 0, 0xff, 0xfc}, {0xff, 0xf1, 0x7c, 0x80, 0, 0xff, 0xfc}, {0xff, 0xf1, 0x50, 0x80, 1, 0xff, 0xfc}} {
		if _, err := copyPackets(bufio.NewReader(bytes.NewReader(header)), io.Discard); err == nil {
			t.Fatalf("accepted %x", header)
		}
	}
}
func TestJoinCopyLong(t *testing.T) {
	dir := t.TempDir()
	var files []string
	var want []float64
	var total int
	for i, seconds := range []float64{120, 125, 130} {
		path := mediatest.Tone(t, dir, fmt.Sprintf("%d.m4b", i), mediatest.ToneOpts{Seconds: seconds, Hz: 440 + i*80, Rate: 44100})
		files = append(files, path)
		want = append(want, float64(total)*1024/44100)
		out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a:0", "-count_packets", "-show_entries", "stream=nb_read_packets", "-of", "csv=p=0", path).Output()
		if err != nil {
			t.Fatal(err)
		}
		count, err := strconv.Atoi(strings.TrimSpace(string(out)))
		if err != nil || count <= 0 {
			t.Fatal(count, err)
		}
		total += count
	}
	starts, err := (Tools{}).JoinCopy(t.Context(), files, dir+"/joined.m4b")
	if err != nil || len(starts) != len(want) {
		t.Fatal(starts, err)
	}
	for i, start := range starts {
		if math.Abs(start-want[i]) > 1e-7 {
			t.Fatalf("start %d: got %.9f, want %.9f", i, start, want[i])
		}
	}
}
func TestAppendAACPreservesPacketError(t *testing.T) {
	dir := t.TempDir()
	program := dir + "/ffmpeg"
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho 'source warning' >&2\nprintf 'invalid'\nexec sleep 5\n"), 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := os.Create(dir + "/raw")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	_, err = (Tools{FFmpeg: program}).appendAAC(t.Context(), "source.m4b", raw)
	if err == nil || !strings.Contains(err.Error(), "invalid AAC packet") || !strings.Contains(err.Error(), "source warning") || strings.Contains(err.Error(), "signal: killed") {
		t.Fatal(err)
	}
}
func TestAppendAACPreservesWriteError(t *testing.T) {
	dir := t.TempDir()
	path := mediatest.Tone(t, dir, "a.m4b", mediatest.ToneOpts{})
	raw, err := os.Create(dir + "/raw")
	if err != nil {
		t.Fatal(err)
	}
	raw.Close()
	_, err = (Tools{}).appendAAC(t.Context(), path, raw)
	if !errors.Is(err, os.ErrClosed) {
		t.Fatal(err)
	}
}
func TestDecodingFragmentedMessages(t *testing.T) {
	var d Decoding
	messages := []string{"first", "second", "third", "fourth", "fifth", "sixth", strings.Repeat("x", 70000)}
	input := strings.Join(messages, "\n") + "\n"
	for len(input) > 0 {
		n := min(len(input), 37)
		if _, err := d.Write([]byte(input[:n])); err != nil {
			t.Fatal(err)
		}
		input = input[n:]
	}
	if d.Count != len(messages) || !reflect.DeepEqual(d.Messages, messages[:5]) || d.pending != "" {
		t.Fatal(d.Count, d.Messages)
	}
}
func TestFalseFrameCounts(t *testing.T) {
	dir := t.TempDir()
	var files []string
	var source []byte
	var starts []float64
	var total int
	for i := range 40 {
		hz := 440
		if i%2 != 0 {
			hz = 1760
		}
		p := mediatest.Tone(t, dir, fmt.Sprintf("part-%d.mp3", i), mediatest.ToneOpts{Seconds: 1.25, Hz: hz, Rate: []int{22050, 44100, 48000}[i%3], Channels: 1 + i%2})
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		index := bytes.Index(data, []byte("Info"))
		if index < 0 {
			index = bytes.Index(data, []byte("Xing"))
		}
		if index < 0 || binary.BigEndian.Uint32(data[index+4:])&1 == 0 {
			t.Fatal("missing frame count")
		}
		// FFmpeg 9 writes only 47 of LAME's 576 delay samples at 22.05 kHz.
		// The full Xing header packs the delay and padding into two 12-bit fields.
		if i%3 == 0 && binary.BigEndian.Uint32(data[index+4:]) == 15 {
			delay := data[index+141:]
			packed := binary.BigEndian.Uint16(delay)
			if packed>>4 == 47 {
				binary.BigEndian.PutUint16(delay, 576<<4|packed&15)
			}
		}
		n := binary.BigEndian.Uint32(data[index+8:])
		if i%2 == 0 {
			n /= 2
		} else {
			n *= 2
		}
		binary.BigEndian.PutUint32(data[index+8:], n)
		os.WriteFile(p, data, 0666)
		starts = append(starts, float64(total)/44100)
		pcm := samples(t, p)
		source = append(source, pcm...)
		total += len(pcm) / 2
		files = append(files, p)
	}
	dest := dir + "/joined.m4b"
	joined, err := (Tools{}).JoinEncode(t.Context(), files, dest, Target{"aac", 64, 44100, 1})
	if err != nil {
		t.Fatal(err)
	}
	data := samples(t, dest)
	if math.Abs(float64(len(data)/2-total)/44100) > .1 {
		t.Fatal("lost samples", len(data)/2, total)
	}
	for i, start := range starts {
		if math.Abs(joined[i]-start) > 1e-8 {
			t.Fatal(i, joined[i], start)
		}
		hz := 440
		if i%2 != 0 {
			hz = 1760
		}
		toneAt(t, data, start+.01, hz)
		end := float64(total) / 44100
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		toneAt(t, data, start+.9, hz)
		for j := int(start * 44100); j+220 < int(end*44100); j += 220 {
			original := tonePower(source, j, hz)
			if original > 10000 && tonePower(data, j, hz) < original*.5 {
				t.Fatal("shortened tone", i, j, hz)
			}
		}
		if i == 0 {
			continue
		}
		boundary := int(start * 44100)
		for _, offset := range []int{-220, 220} {
			at := boundary + offset - 110
			if tonePower(data, at, hz) < .5*tonePower(source, at, hz) {
				t.Fatal(i, start, offset)
			}
		}
	}
}
func tonePower(data []byte, at, hz int) float64 {
	var x, y float64
	for j := at; j < at+220; j++ {
		sample := float64(int16(binary.LittleEndian.Uint16(data[j*2:])))
		a := 2 * math.Pi * float64(hz*j) / 44100
		x += sample * math.Cos(a)
		y += sample * math.Sin(a)
	}
	return math.Hypot(x, y)
}
func TestEncodeProcessFailure(t *testing.T) {
	dir := t.TempDir()
	path := mediatest.Tone(t, dir, "a.mp3", mediatest.ToneOpts{Seconds: 2})
	for _, v := range []struct{ file, encoder, reason string }{{dir + "/missing.mp3", "aac", "missing.mp3"}, {path, "missing_encoder", "missing_encoder"}} {
		_, err := (Tools{}).JoinEncode(t.Context(), []string{v.file}, dir+"/out.m4b", Target{v.encoder, 64, 44100, 1})
		if err == nil || !strings.Contains(err.Error(), v.reason) || strings.Contains(err.Error(), "signal: killed") {
			t.Fatal(err)
		}
		if _, err = os.Stat(dir + "/out.m4b"); !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

func TestNativeAACSampleClock(t *testing.T) {
	for _, target := range []Target{
		{"aac", 64, 44100, 1}, {"aac", 96, 48000, 1},
		{"aac", 64, 44100, 2}, {"aac", 128, 48000, 2},
	} {
		dir := t.TempDir()
		var files []string
		var total int
		var want []float64
		for i, n := range []int{12001, 23003, 17007} {
			want = append(want, float64(total)/float64(target.SampleRate))
			total += n
			files = append(files, mediatest.Tone(t, dir, fmt.Sprintf("%d.wav", i), mediatest.ToneOpts{
				Seconds: float64(n) / float64(target.SampleRate), Rate: target.SampleRate, Channels: target.Channels, Hz: 440 + 440*i,
			}))
		}
		dest := dir + "/joined.m4b"
		starts, err := (Tools{}).JoinEncode(t.Context(), files, dest, target)
		if err != nil || !reflect.DeepEqual(starts, want) {
			t.Fatal(target, starts, want, err)
		}
		clock, err := run(t.Context(), "ffprobe", "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=duration_ts", "-of", "csv=p=0", dest)
		if err != nil || strings.TrimSpace(string(clock)) != strconv.Itoa(total) {
			t.Fatal(target, "samples", string(clock), "want", total, err)
		}
		pcm, err := run(t.Context(), "ffmpeg", "-v", "error", "-i", dest, "-f", "s16le", "-")
		// FFmpeg 9 trims the final AAC frame to the edit list. Older decoders return the padded frame.
		frame := 2 * target.Channels
		padded := (total + 1023) / 1024 * 1024
		if err != nil || (len(pcm) != total*frame && len(pcm) != padded*frame) {
			t.Fatal(target, "decoded bytes", len(pcm), err)
		}
	}
}
