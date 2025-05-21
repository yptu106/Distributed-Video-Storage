// Lab 7: Implement a web server

package web

import (
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"
	"time"
)

type server struct {
	Addr string
	Port int

	metadataService VideoMetadataService
	contentService  VideoContentService

	mux *http.ServeMux
}

// server will read and write data through the two interfaces
func NewServer(
	metadataService VideoMetadataService,
	contentService VideoContentService,
) *server {
	return &server{
		metadataService: metadataService,
		contentService:  contentService,
	}
}

func (s *server) Start(lis net.Listener) error {
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("/upload", s.handleUpload)
	s.mux.HandleFunc("/videos/", s.handleVideo)
	s.mux.HandleFunc("/content/", s.handleVideoContent)
	s.mux.HandleFunc("/", s.handleIndex)

	return http.Serve(lis, s.mux)
}

// get
func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	// get the list of videos
	videos, err := s.metadataService.List()
	if err != nil {
		http.Error(w, "Failed to list videos", http.StatusInternalServerError)
		return
	}

	// // if no videos exist, return a 404
	// if len(videos) == 0 {
	// 	http.Error(w, "No videos found", http.StatusNotFound)
	// 	return
	// }

	var data []struct {
		Id 	   string
		EscapedId string
		UploadTime string
	}

	for _, video := range videos {
		data = append(data, struct{
			Id        string
			EscapedId string
			UploadTime string
		}{
			Id:        video.Id,
			EscapedId: url.PathEscape(video.Id),
			UploadTime: video.UploadedAt.Format("2006-01-02 15:04:05"),
		})
	}

	tmpl, err := template.New("index").Parse(indexHTML)
	if err != nil {
		http.Error(w, "Failed to parse index template", http.StatusInternalServerError)
		return
	}

	if err := tmpl.Execute(w, data); err != nil {
		http.Error(w, "Failed to render index page", http.StatusInternalServerError)
		return
	}
}

func (s *server) handleUpload(w http.ResponseWriter, r *http.Request) {
	// parse multipart form
	err := r.ParseMultipartForm(32 << 20) // 32 MB limit
	if err != nil {
		http.Error(w, "Failed to parse form", http.StatusBadRequest)
		return
	}

	// get uploaded file
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "Failed to get file", http.StatusBadRequest)
		return
	}
	defer file.Close()

	// derive videoId from filename
	filename := header.Filename
	videoId := strings.TrimSuffix(filename, ".mp4")

	// check if videoId already exists
	if _, err := s.metadataService.Read(videoId); err == nil {
		http.Error(w, "Video ID already exists", http.StatusConflict)
		return
	}

	// create a temporary working directory
	// to prevent partial or corrupted uploads
	tempDir, err := os.MkdirTemp("", "upload-*")
	if err != nil {
		http.Error(w, "Failed to create temporary directory", http.StatusInternalServerError)
		return
	}
	defer os.RemoveAll(tempDir) // clean up

	// file has to be uploaded to disk because ffmpeg expects a file path
	videoPath := filepath.Join(tempDir, "input.mp4")
	outFile, err := os.Create(videoPath)  // temp file to save the uploaded mp4 before conversion
	if err != nil {
		http.Error(w, "Failed to create temporary file", http.StatusInternalServerError)
		return
	}
	defer outFile.Close()

	if _, err := io.Copy(outFile, file); err != nil {
		http.Error(w, "Failed to save file", http.StatusInternalServerError)
		return
	}

	// run ffmpeg to convert to MPEF-DASH
	manifestPath := filepath.Join(tempDir, "manifest.mpd")
	cmd := exec.Command("ffmpeg",
			"-i", videoPath, // input file
			"-c:v", "libx264", // video codec
			"-c:a", "aac", // audio codec
			"-bf", "1", // max 1 b-frame
			"-keyint_min", "120", // minimum keyframe interval
			"-g", "120", // keyframe every 120 frames
			"-sc_threshold", "0", // scene change threshold
			"-b:v", "3000k", // video bitrate
			"-b:a", "128k", // audio bitrate
			"-f", "dash", // dash format
			"-use_timeline", "1", // use timeline
			"-use_template", "1", // use template
			"-init_seg_name", "init-$RepresentationID$.m4s", // init segment naming
			"-media_seg_name", "chunk-$RepresentationID$-$Number%05d$.m4s", // media segment naming
			"-seg_duration", "4", // segment duration in seconds
			manifestPath) // output file
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		http.Error(w, "Failed to convert video", http.StatusInternalServerError)
		return
	}

	// upload manifest and segments to content service
	err = filepath.Walk(tempDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}

		relName := filepath.Base(path)

		// skip input.mp4 (the original uploaded file)
		if relName == "input.mp4" {
			return nil
		}

		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return s.contentService.Write(videoId, relName, content)
	})
	if err != nil {
		http.Error(w, "Failed to upload video content", http.StatusInternalServerError)
		return
	}

	// save metadata to metadata service
	if err := s.metadataService.Create(videoId, time.Now()); err != nil {
		http.Error(w, "Failed to save video metadata", http.StatusInternalServerError)
		return
	}

	// redirect to landing page
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// returns the HTML page for a video
// e.g., /videos/CSE-X24 returns the HTML page for video CSE-X24
func (s *server) handleVideo(w http.ResponseWriter, r *http.Request) {
	videoId := r.URL.Path[len("/videos/"):]
	log.Println("Video ID:", videoId)

	// look up metadata to check if video exists
	video, err := s.metadataService.Read(videoId)
	if err != nil || video == nil {
		http.Error(w, "Video not found", http.StatusInternalServerError)
		return
	}

	// prepare template data
	data := struct {
		Id 			string
		UploadedAt 	string
	} {
		Id: video.Id,
		UploadedAt: video.UploadedAt.Format("2006-01-02 15:04:05"),
	}

	// parse and execute template
	tmpl, err := template.New("video").Parse(videoHTML)
	if err != nil {
		http.Error(w, "Failed to parse video template", http.StatusInternalServerError)
		return
	}

	if err := tmpl.Execute(w, data); err != nil {
		http.Error(w, "Failed to render video page", http.StatusInternalServerError)
		return
	}
}

// serving video content
// e.g., /content/CSE-X24/manifest.mpd returns the content of manifest.mpd for video CSE-X24
func (s *server) handleVideoContent(w http.ResponseWriter, r *http.Request) {
	// parse /content/<videoId>/<filename>
	videoId := r.URL.Path[len("/content/"):]
	parts := strings.Split(videoId, "/")
	if len(parts) != 2 {
		http.Error(w, "Invalid content path", http.StatusBadRequest)
		return
	}
	videoId = parts[0]
	filename := parts[1]
	log.Println("Video ID:", videoId, "Filename:", filename)
	

	// read file content
	data, err := s.contentService.Read(videoId, filename)
	if err != nil {
		http.Error(w, "Failed to read video content", http.StatusInternalServerError)
		return
	}

	// write content to response
	w.WriteHeader(http.StatusOK)
	w.Write(data)
}
