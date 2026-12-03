package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type Post struct {
	gorm.Model
	Slug  string `gorm:"uniqueIndex:idx_slug"`
	Title string
	Body  string
}

// Session is a logged-in browser. TokenHash is the hex SHA-256 of the random
// cookie value, so a leaked database cannot be used to log in.
type Session struct {
	ID        uint   `gorm:"primaryKey"`
	TokenHash string `gorm:"uniqueIndex"`
	CreatedAt time.Time
	ExpiresAt time.Time `gorm:"index"`
}

var db *gorm.DB

// defaultDBPath is relative to the working directory, so run the server from the
// repo root (as `go run ./src/cmd` does). Set DB_PATH to use a different file; the
// Docker setup sets it to /app/data/sqlite.db, with src/store/data mounted there.
const defaultDBPath = "src/store/data/sqlite.db"

func dbPath() string {
	if p := os.Getenv("DB_PATH"); p != "" {
		return p
	}
	return defaultDBPath
}

func Open() *gorm.DB {
	path := dbPath()

	// SQLite creates the file but not its folder, so make sure the folder exists.
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	if abs, err := filepath.Abs(path); err == nil {
		log.Printf("database: %s", abs)
	}

	var err error
	db, err = gorm.Open(sqlite.Open(path), &gorm.Config{})

	if err != nil {
		panic(err)
	}
	return db
}

func Migrate() *gorm.DB {
	if db == nil {
		Open()
	}
	if err := db.AutoMigrate(&Post{}, &Session{}); err != nil {
		panic(err)
	}
	return db
}

/*
================
Helper Functions
================
*/
func CreatePost(title string, body string) (Post, error) {
	token, err := generateHash(32)
	if err != nil {
		return Post{}, err
	}

	newPost := Post{Title: title, Body: body, Slug: token}

	if res := db.Create(&newPost); res.Error != nil {
		return Post{}, res.Error
	}

	return newPost, nil
}

// ErrNotFound is returned by lookups that match no row.
var ErrNotFound = errors.New("not found")

// ListPosts returns all posts, newest first.
func ListPosts() ([]Post, error) {
	var posts []Post
	if res := db.Order("created_at desc, id desc").Find(&posts); res.Error != nil {
		return nil, res.Error
	}
	return posts, nil
}

// GetPostBySlug returns the post with the given slug, or ErrNotFound.
func GetPostBySlug(slug string) (Post, error) {
	var posts []Post
	if res := db.Where("slug = ?", slug).Limit(1).Find(&posts); res.Error != nil {
		return Post{}, res.Error
	}
	if len(posts) == 0 {
		return Post{}, ErrNotFound
	}
	return posts[0], nil
}

/*
========
Sessions
========
*/

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CreateSession stores a new session and returns the cookie token. Only the
// token's hash is saved.
func CreateSession(ttl time.Duration) (string, error) {
	token, err := generateHash(32)
	if err != nil {
		return "", err
	}
	now := time.Now()
	s := Session{TokenHash: hashToken(token), CreatedAt: now, ExpiresAt: now.Add(ttl)}
	if res := db.Create(&s); res.Error != nil {
		return "", res.Error
	}
	return token, nil
}

// SessionValid reports whether token belongs to an unexpired session.
func SessionValid(token string) bool {
	if token == "" || len(token) > 128 {
		return false
	}
	var n int64
	res := db.Model(&Session{}).Where("token_hash = ? AND expires_at > ?", hashToken(token), time.Now()).Count(&n)
	return res.Error == nil && n > 0
}

// DeleteSession removes the session for token, if any.
func DeleteSession(token string) error {
	return db.Where("token_hash = ?", hashToken(token)).Delete(&Session{}).Error
}

// PruneSessions deletes expired sessions.
func PruneSessions() error {
	return db.Where("expires_at <= ?", time.Now()).Delete(&Session{}).Error
}

/*
=================
Hashing function
=================
*/
func generateHash(s int) (string, error) {
	// b, err := generateRandBytes(s)

	// return base64.URLEncoding.EncodeToString(b), err
	b := make([]byte, s)
	_, err := rand.Read(b)

	if err != nil {
		panic(err)
	}

	return base64.URLEncoding.EncodeToString(b), err
}

// DB returns the open database (used by tests).
func DB() *gorm.DB { return db }
