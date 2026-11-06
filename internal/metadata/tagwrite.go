// Package metadata implements stage 04: BPM analysis, lossless tag-write,
// external-API enrichment and multi-size cover generation.
package metadata

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/bogem/id3v2/v2"
	flacpicture "github.com/go-flac/flacpicture"
	flacvorbis "github.com/go-flac/flacvorbis"
	flac "github.com/go-flac/go-flac"
)

// ErrUnsupportedFormat is returned for extensions without a lossless writer.
var ErrUnsupportedFormat = errors.New("tag-write: unsupported format")

// Tags holds the fields that may be written back to a media file. Zero-valued
// fields are left untouched, so callers patch only what they intend to change.
type Tags struct {
	Title     string
	Artist    string
	Album     string
	Genre     string
	Year      int
	Track     int
	BPM       int
	Lyrics    string
	CoverJPEG []byte // optional embedded front cover (JPEG bytes)
}

func (t Tags) empty() bool {
	return t.Title == "" && t.Artist == "" && t.Album == "" && t.Genre == "" &&
		t.Year == 0 && t.Track == 0 && t.BPM == 0 && t.Lyrics == "" && len(t.CoverJPEG) == 0
}

// WriteTags writes the given tags into the file at path WITHOUT re-encoding the
// audio stream. If backupDir is non-empty a copy of the original is made first.
func WriteTags(path string, t Tags, backupDir string) error {
	if t.empty() {
		return nil
	}
	if backupDir != "" {
		if err := backupFile(path, backupDir); err != nil {
			return fmt.Errorf("backup before tag-write: %w", err)
		}
	}

	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3":
		return writeMP3Tags(path, t)
	case ".flac":
		return writeFLACTags(path, t)
	default:
		return fmt.Errorf("%w: %s", ErrUnsupportedFormat, filepath.Ext(path))
	}
}

// SupportsTagWrite reports whether WriteTags can handle the file's format.
func SupportsTagWrite(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3", ".flac":
		return true
	}
	return false
}

func writeMP3Tags(path string, t Tags) error {
	tag, err := id3v2.Open(path, id3v2.Options{Parse: true})
	if err != nil {
		return fmt.Errorf("open mp3 tags: %w", err)
	}
	defer tag.Close()

	if t.Title != "" {
		tag.SetTitle(t.Title)
	}
	if t.Artist != "" {
		tag.SetArtist(t.Artist)
	}
	if t.Album != "" {
		tag.SetAlbum(t.Album)
	}
	if t.Genre != "" {
		tag.SetGenre(t.Genre)
	}
	if t.Year != 0 {
		tag.SetYear(strconv.Itoa(t.Year))
	}
	if t.Track != 0 {
		tag.AddTextFrame(tag.CommonID("Track number/Position in set"), tag.DefaultEncoding(), strconv.Itoa(t.Track))
	}
	if t.BPM != 0 {
		tag.AddTextFrame("TBPM", tag.DefaultEncoding(), strconv.Itoa(t.BPM))
	}
	if t.Lyrics != "" {
		tag.AddUnsynchronisedLyricsFrame(id3v2.UnsynchronisedLyricsFrame{
			Encoding:          tag.DefaultEncoding(),
			Language:          "eng",
			ContentDescriptor: "",
			Lyrics:            t.Lyrics,
		})
	}
	if len(t.CoverJPEG) > 0 {
		tag.AddAttachedPicture(id3v2.PictureFrame{
			Encoding:    tag.DefaultEncoding(),
			MimeType:    "image/jpeg",
			PictureType: id3v2.PTFrontCover,
			Description: "Front cover",
			Picture:     t.CoverJPEG,
		})
	}

	if err := tag.Save(); err != nil {
		return fmt.Errorf("save mp3 tags: %w", err)
	}
	return nil
}

func writeFLACTags(path string, t Tags) error {
	f, err := flac.ParseFile(path)
	if err != nil {
		return fmt.Errorf("parse flac: %w", err)
	}

	// Locate (or create) the Vorbis comment block.
	var cmt *flacvorbis.MetaDataBlockVorbisComment
	cmtIdx := -1
	for i, meta := range f.Meta {
		if meta.Type == flac.VorbisComment {
			cmt, err = flacvorbis.ParseFromMetaDataBlock(*meta)
			if err != nil {
				return fmt.Errorf("parse vorbis comment: %w", err)
			}
			cmtIdx = i
			break
		}
	}
	if cmt == nil {
		cmt = flacvorbis.New()
	}

	setVorbis(cmt, flacvorbis.FIELD_TITLE, t.Title)
	setVorbis(cmt, flacvorbis.FIELD_ARTIST, t.Artist)
	setVorbis(cmt, flacvorbis.FIELD_ALBUM, t.Album)
	setVorbis(cmt, flacvorbis.FIELD_GENRE, t.Genre)
	if t.Year != 0 {
		setVorbis(cmt, flacvorbis.FIELD_DATE, strconv.Itoa(t.Year))
	}
	if t.Track != 0 {
		setVorbis(cmt, flacvorbis.FIELD_TRACKNUMBER, strconv.Itoa(t.Track))
	}
	if t.BPM != 0 {
		setVorbis(cmt, "BPM", strconv.Itoa(t.BPM))
	}
	if t.Lyrics != "" {
		setVorbis(cmt, "LYRICS", t.Lyrics)
	}

	cmtBlock := cmt.Marshal()
	if cmtIdx >= 0 {
		f.Meta[cmtIdx] = &cmtBlock
	} else {
		f.Meta = append(f.Meta, &cmtBlock)
	}

	if len(t.CoverJPEG) > 0 {
		pic, perr := flacpicture.NewFromImageData(flacpicture.PictureTypeFrontCover, "Front cover", t.CoverJPEG, "image/jpeg")
		if perr == nil {
			// replace any existing picture block
			out := f.Meta[:0]
			for _, m := range f.Meta {
				if m.Type != flac.Picture {
					out = append(out, m)
				}
			}
			f.Meta = out
			picBlock := pic.Marshal()
			f.Meta = append(f.Meta, &picBlock)
		}
	}

	if err := f.Save(path); err != nil {
		return fmt.Errorf("save flac: %w", err)
	}
	return nil
}

// setVorbis replaces all existing entries for key with a single value (no-op for empty).
func setVorbis(cmt *flacvorbis.MetaDataBlockVorbisComment, key, value string) {
	if value == "" {
		return
	}
	prefix := strings.ToUpper(key) + "="
	kept := cmt.Comments[:0]
	for _, c := range cmt.Comments {
		if !strings.HasPrefix(strings.ToUpper(c), prefix) {
			kept = append(kept, c)
		}
	}
	cmt.Comments = kept
	_ = cmt.Add(key, value)
}

// backupFile keeps a copy of the ORIGINAL under backupDir, mirroring the
// file's own path (basenames like «01 - Intro.mp3» collide across albums). An
// existing backup is never overwritten: the first copy is the untouched
// original, later writes would only save our own previous edit.
func backupFile(path, backupDir string) error {
	rel := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(path)), "/")
	dst := filepath.Join(backupDir, filepath.FromSlash(rel))
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return nil
}
