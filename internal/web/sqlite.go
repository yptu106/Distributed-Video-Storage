// Lab 7: Implement a SQLite video metadata service

package web

import (
	"database/sql"
	"errors"
	"log"
	"os"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type SQLiteVideoMetadataService struct{
	db *sql.DB
}

func NewSQLiteVideoMetadataService(dbPath string) (*SQLiteVideoMetadataService, error) {
	// check if dbPath exits
	_, err := os.Stat(dbPath)
	dfExists := !errors.Is(err, os.ErrNotExist)

	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		log.Fatalf("failed to open database: %s", err)
		return nil, err;
	}

	// Create the videos table if it doesn't exist
	if !dfExists {
		createTableCommand := `
		CREATE TABLE videos (
			id TEXT PRIMARY KEY, 
			uploaded_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`
		_, err = db.Exec(createTableCommand)

		if err != nil {
			log.Fatalf("failed to create table: %s", err)
			return nil, err
		}
		log.Println("Created videos table")
	}

	return &SQLiteVideoMetadataService{db: db}, nil
}

// implement the VideoMetadataService interface
func (s *SQLiteVideoMetadataService) Read(id string) (*VideoMetadata, error) {
	// there should only be one row with the given id
	row := s.db.QueryRow("SELECT id, uploaded_at FROM videos WHERE id = ?", id)
	video := &VideoMetadata{}
	err := row.Scan(&video.Id, &video.UploadedAt)
	if err != nil {
		return nil, err
	}
	return video, nil
}

func (s *SQLiteVideoMetadataService) List() ([]VideoMetadata, error) {
	rows, err := s.db.Query("SELECT id, uploaded_at FROM videos")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var videos []VideoMetadata
	for rows.Next() {
		video := &VideoMetadata{}
		if err := rows.Scan(&video.Id, &video.UploadedAt); err != nil {
			return nil, err
		}
		videos = append(videos, *video)
	}
	return videos, nil
}

func (s *SQLiteVideoMetadataService) Create(videoId string, uploadedAt time.Time) error {
	// check if the videoId already exists
	_, err := s.Read(videoId)
	if err == nil {
		return errors.New("videoId already exists")
	}

	// insert the new video
	_, err = s.db.Exec("INSERT INTO videos (id, uploaded_at) VALUES (?, ?)", videoId, uploadedAt)
	if err != nil {
		return err
	}
	
	return nil
}

// Uncomment the following line to ensure SQLiteVideoMetadataService implements VideoMetadataService
var _ VideoMetadataService = (*SQLiteVideoMetadataService)(nil)
