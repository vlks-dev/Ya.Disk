package audioutil

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/abema/go-mp4"
	"github.com/go-audio/wav"
	"github.com/hajimehoshi/go-mp3"
)

// ErrUnsupportedFormat — длительность не определена для этого формата.
var ErrUnsupportedFormat = errors.New("длительность: неподдерживаемый или неразобранный формат")

// Duration возвращает длительность аудио и true, если она определена надёжно.
func Duration(path string) (d time.Duration, ok bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false, err
	}
	defer f.Close()

	head := make([]byte, 12)
	if _, err := io.ReadFull(f, head); err != nil {
		return 0, false, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, false, err
	}

	// WAV
	if string(head[0:4]) == "RIFF" && string(head[8:12]) == "WAVE" {
		dur, e := wavDuration(f)
		if e != nil {
			return 0, false, e
		}
		return dur, true, nil
	}

	// MP4 / M4A (ftyp в байтах 4–8)
	if len(head) >= 8 && string(head[4:8]) == "ftyp" {
		dur, e := mp4Duration(f)
		if e != nil {
			return 0, false, e
		}
		return dur, true, nil
	}

	// MP3 (ID3 или sync 0xFFEx)
	if string(head[0:3]) == "ID3" || (head[0] == 0xff && (head[1]&0xe0) == 0xe0) {
		dur, e := mp3Duration(f)
		if e != nil {
			return 0, false, e
		}
		return dur, true, nil
	}

	return 0, false, ErrUnsupportedFormat
}

func wavDuration(r io.ReadSeeker) (time.Duration, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	dec := wav.NewDecoder(r)
	dec.ReadInfo()
	if err := dec.Err(); err != nil {
		return 0, fmt.Errorf("wav: %w", err)
	}
	dur, err := dec.Duration()
	if err != nil {
		return 0, fmt.Errorf("wav: %w", err)
	}
	if dur <= 0 {
		return 0, fmt.Errorf("wav: нулевая длительность")
	}
	fmt.Println("Call duration:", dur)
	return dur, nil
}

func mp4Duration(r io.ReadSeeker) (time.Duration, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	info, err := mp4.Probe(r)
	if err != nil {
		return 0, err
	}
	if info.Timescale == 0 || info.Duration == 0 {
		// Пробуем аудиодорожку
		for _, tr := range info.Tracks {
			if tr.Codec != mp4.CodecMP4A {
				continue
			}
			if tr.Timescale == 0 || tr.Duration == 0 {
				continue
			}
			sec := float64(tr.Duration) / float64(tr.Timescale)
			return time.Duration(sec * float64(time.Second)), nil
		}
		return 0, fmt.Errorf("mp4: нет длительности")
	}
	sec := float64(info.Duration) / float64(info.Timescale)
	return time.Duration(sec * float64(time.Second)), nil
}

// go-mp3 отдаёт стерео PCM по 4 байта на сэмпл-тик (L+R 16-bit).
func mp3Duration(r io.ReadSeeker) (time.Duration, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	rc := io.NopCloser(r)
	dec, err := mp3.NewDecoder(rc)
	if err != nil {
		return 0, err
	}
	buf := make([]byte, 8192)
	var pcmBytes int64
	sr := dec.SampleRate()
	for {
		n, readErr := dec.Read(buf)
		pcmBytes += int64(n)
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return 0, readErr
		}
	}
	if sr <= 0 {
		return 0, fmt.Errorf("mp3: sample rate=0")
	}
	samples := pcmBytes / 4
	sec := float64(samples) / float64(sr)
	return time.Duration(sec * float64(time.Second)), nil
}
