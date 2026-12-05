package handlers

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/madamgy/recipie/internal/aidraft"
	"github.com/madamgy/recipie/internal/book"
	"github.com/madamgy/recipie/internal/bookdocx"
	"github.com/madamgy/recipie/internal/portal"
	"github.com/madamgy/recipie/internal/profile"
	"golang.org/x/sys/unix"
)

func TestSourceRejectionDoesNotReturnPartialBookSet(t *testing.T) {
	pool := testPool(t)
	for _, language := range []string{"bn", "hi"} {
		t.Run(language, func(t *testing.T) {
			h := New(pool, aidraft.Disabled)
			calls := 0
			h.finalize = bindingFinalizer
			h.reader = func(_ context.Context, request bookdocx.Request, options book.ReaderOptions) (book.ReaderResult, error) {
				calls++
				t.Fatal("reader called after mandatory source became unavailable")
				return book.ReaderResult{}, nil
			}
			s := profile.Stored{DisplayName: "Synthetic source rejection", DateOfBirth: time.Now().UTC().AddDate(0, -36, 0), LanguageID: language}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/books/generate", nil)
			recordInlineBookInput(req, s)
			response, _, ok := h.renderSetWithPhotos(rec, req, s, nil, nil, nil)
			if ok || calls != 0 || rec.Code != http.StatusInternalServerError {
				t.Fatalf("rejection accepted: success=%t calls=%d status=%d", ok, calls, rec.Code)
			}
			if !strings.Contains(rec.Body.String(), "Book 1 oral care forms source is unavailable") || !strings.Contains(rec.Body.String(), "verified translation") || strings.Contains(rec.Body.String(), "data:application/pdf") {
				t.Fatalf("unexpected response: %s", rec.Body.String())
			}
			if response.Audit != nil || len(response.pdfs[0]) != 0 || len(response.pdfs[1]) != 0 || len(response.docx[0]) != 0 || len(response.docx[1]) != 0 {
				t.Fatal("rejected render returned documents or a success audit")
			}
		})
	}
}

func TestSourceRejectionInlineRoutes(t *testing.T) {
	pool := testPool(t)
	h := New(pool, aidraft.Disabled)
	h.finalize = bindingFinalizer
	h.reader = func(_ context.Context, _ bookdocx.Request, _ book.ReaderOptions) (book.ReaderResult, error) {
		return book.ReaderResult{}, errors.New("reader called after mandatory source became unavailable")
	}
	router := chi.NewRouter()
	router.Post("/api/books/generate", h.BookGenerate)
	router.Post("/api/books/generate.printed", h.BookGeneratePrinted)
	router.Post("/api/books/generate.zip", h.BookGenerateZip)
	router.Post("/api/books/generate/{book}.pdf", h.BookGenerateOne)
	for _, language := range []string{"bn", "hi"} {
		for _, route := range []string{"/api/books/generate", "/api/books/generate.printed", "/api/books/generate.zip", "/api/books/generate/book1.pdf", "/api/books/generate/book2.pdf"} {
			t.Run(language+route, func(t *testing.T) {
				body, err := json.Marshal(map[string]any{
					"display_name":  "Synthetic source rejection",
					"date_of_birth": time.Now().UTC().AddDate(0, -36, 0).Format(dateLayout),
					"language_id":   language,
				})
				if err != nil {
					t.Fatal(err)
				}
				out := httptest.NewRecorder()
				router.ServeHTTP(out, httptest.NewRequest(http.MethodPost, route, bytes.NewReader(body)))
				if out.Code != http.StatusInternalServerError || !strings.Contains(out.Body.String(), "Book 1 oral care forms source is unavailable") || !strings.Contains(out.Body.String(), "verified translation") {
					t.Fatalf("unexpected rejection status=%d body=%s", out.Code, out.Body.String())
				}
				if strings.Contains(out.Body.String(), "%PDF") || strings.Contains(out.Body.String(), "data:application/pdf") || strings.Contains(out.Body.String(), `"generation_audit"`) {
					t.Fatal("rejected route returned a document or success audit")
				}
			})
		}
	}
}

func TestSourceRejectionStoredAndRegistrationRoutes(t *testing.T) {
	if os.Getenv("BOOK_SOURCE_REJECTION_DB") != "1" {
		t.Skip("admitted isolated source-rejection database required")
	}
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("admitted isolated database URL required")
	}
	receiptDir := os.Getenv("BOOK_SOURCE_REJECTION_RECEIPTS")
	if !filepath.IsAbs(receiptDir) {
		t.Fatal("absolute private fixture receipt directory required")
	}
	pool := testPool(t)
	h := New(pool, aidraft.Disabled)
	h.finalize = bindingFinalizer
	h.reader = func(_ context.Context, _ bookdocx.Request, _ book.ReaderOptions) (book.ReaderResult, error) {
		return book.ReaderResult{}, errors.New("reader called after mandatory source became unavailable")
	}
	ctx := context.Background()
	for _, language := range []string{"bn", "hi"} {
		fixtureStop := false
		t.Run(language, func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			tokenBytes := make([]byte, 32)
			if _, err := rand.Read(tokenBytes); err != nil {
				t.Fatal(err)
			}
			token := hex.EncodeToString(tokenBytes)
			digest := sha256.Sum256([]byte(token))
			emailID := make([]byte, 16)
			if _, err := rand.Read(emailID); err != nil {
				t.Fatal(err)
			}
			var staffID string
			if err := tx.QueryRow(ctx, `INSERT INTO app_private.staff_account(id,name,email,role) VALUES(gen_random_uuid(),'Synthetic source rejection',$1,'admin') RETURNING id`, hex.EncodeToString(emailID)+"@example.invalid").Scan(&staffID); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO app_private.staff_session(token_hash,staff_id,expires_at) VALUES($1,$2,now()+interval '1 hour')`, hex.EncodeToString(digest[:]), staffID); err != nil {
				t.Fatal(err)
			}
			var suffix string
			if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&suffix); err != nil {
				t.Fatal(err)
			}
			s := profile.Stored{ChildID: "SOURCE-REJECTION-" + suffix, DisplayName: "Synthetic source rejection", DateOfBirth: time.Now().UTC().AddDate(0, -36, 0), LanguageID: language}
			if _, err := tx.Exec(ctx, `INSERT INTO child_profile(child_id,display_name,date_of_birth,language_id,created_by) VALUES($1,$2,$3,$4,'source-rejection-test')`, s.ChildID, s.DisplayName, s.DateOfBirth, s.LanguageID); err != nil {
				t.Fatal(err)
			}
			var registrationID string
			if err := tx.QueryRow(ctx, `INSERT INTO app_private.consultation_registration(token_hash,guardian_name,child_name,date_of_birth,phone,child_id,assigned_doctor_id) VALUES($1,'Synthetic Guardian',$2,$3,'+919999990017',$4,$5) RETURNING id`, suffix, s.DisplayName, s.DateOfBirth, s.ChildID, staffID).Scan(&registrationID); err != nil {
				t.Fatal(err)
			}
			uncertain, err := commitSourceRejectionFixture(func() error {
				receipt, err := writeSourceRejectionReceipt(receiptDir, sourceRejectionReceipt{
					StaffID: staffID, ChildID: s.ChildID, RegistrationID: registrationID, SessionDigest: hex.EncodeToString(digest[:]), Language: language,
				})
				if err != nil {
					return err
				}
				t.Logf("isolated synthetic fixture receipt=%s staff=%s child=%s registration=%s session_digest=%x", receipt, staffID, s.ChildID, registrationID, digest)
				return nil
			}, func() error { return tx.Commit(ctx) })
			if err != nil {
				fixtureStop = true
				if uncertain {
					t.Fatal("fixture commit outcome uncertain; reconcile the recorded identifiers read-only")
				}
				t.Fatalf("fixture receipt was not durable; stopping before commit: %v", err)
			}
			security := portal.New(pool, portal.Options{})
			auth := func(next http.Handler) http.Handler {
				authenticated := security.RequireStaff(next)
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					r.Header.Set("Authorization", "Bearer "+token)
					authenticated.ServeHTTP(w, r)
				})
			}
			router := chi.NewRouter()
			router.Use(auth)
			router.Get("/api/books/{childID}/preview", h.BookSetPreview)
			router.Get("/api/books/{childID}/books.zip", h.BookSetDownload)
			router.Get("/api/books/{childID}/{book}/preview", h.BookPreview)
			router.Get("/api/books/{childID}/{book}.pdf", h.BookDownload)
			router.Post("/api/registrations/{registrationID}/book-releases", h.GenerateBookReleases)
			body, err := json.Marshal(map[string]any{"child_id": s.ChildID, "display_name": s.DisplayName, "date_of_birth": s.DateOfBirth.Format(dateLayout), "language_id": language})
			if err != nil {
				t.Fatal(err)
			}
			var before int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM app_private.book_release WHERE registration_id=$1`, registrationID).Scan(&before); err != nil {
				t.Fatal(err)
			}
			for _, route := range []struct{ method, path string }{
				{http.MethodGet, "/api/books/" + s.ChildID + "/preview"},
				{http.MethodGet, "/api/books/" + s.ChildID + "/books.zip"},
				{http.MethodGet, "/api/books/" + s.ChildID + "/book1/preview"},
				{http.MethodGet, "/api/books/" + s.ChildID + "/book1.pdf"},
				{http.MethodPost, "/api/registrations/" + registrationID + "/book-releases"},
			} {
				out := httptest.NewRecorder()
				router.ServeHTTP(out, httptest.NewRequest(route.method, route.path, bytes.NewReader(body)))
				if out.Code != http.StatusInternalServerError || !strings.Contains(out.Body.String(), "Book 1 oral care forms source is unavailable") || !strings.Contains(out.Body.String(), "verified translation") || strings.Contains(out.Body.String(), "%PDF") || strings.Contains(out.Body.String(), `"generation_audit"`) {
					t.Fatalf("%s %s: status=%d body=%s", route.method, route.path, out.Code, out.Body.String())
				}
			}
			var after int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM app_private.book_release WHERE registration_id=$1`, registrationID).Scan(&after); err != nil {
				t.Fatal(err)
			}
			if after != before {
				t.Fatalf("rejected generation changed release count: before=%d after=%d", before, after)
			}
		})
		if fixtureStop {
			t.Fatal("fixture setup stopped; reconcile any uncertain commit read-only before another run")
		}
	}
}

func commitSourceRejectionFixture(writeReceipt, commit func() error) (bool, error) {
	if err := writeReceipt(); err != nil {
		return false, err
	}
	if err := commit(); err != nil {
		return true, errors.New("fixture commit outcome uncertain")
	}
	return false, nil
}

func TestSourceRejectionFixtureCommitBoundary(t *testing.T) {
	sentinel := errors.New("synthetic receipt failure")
	calls := 0
	uncertain, err := commitSourceRejectionFixture(func() error { return sentinel }, func() error { calls++; return nil })
	if !errors.Is(err, sentinel) || uncertain || calls != 0 {
		t.Fatal("receipt failure did not stop before commit")
	}
	uncertain, err = commitSourceRejectionFixture(func() error { return nil }, func() error { calls++; return sentinel })
	if err == nil || !uncertain || calls != 1 {
		t.Fatal("uncertain commit was not reported exactly once")
	}
	uncertain, err = commitSourceRejectionFixture(func() error { return nil }, func() error { calls++; return nil })
	if err != nil || uncertain || calls != 2 {
		t.Fatal("successful fixture commit was not reported")
	}
}

type sourceRejectionReceipt struct {
	StaffID         string `json:"staff_id"`
	ChildID         string `json:"child_id"`
	RegistrationID  string `json:"registration_id"`
	SessionDigest   string `json:"session_digest"`
	Language        string `json:"language"`
	DirectoryDevice uint64 `json:"directory_device"`
	DirectoryInode  uint64 `json:"directory_inode"`
}

func TestSourceRejectionReceiptDirectoryGuards(t *testing.T) {
	for _, dir := range []string{"", "/", "relative", "/tmp/../tmp", "/proc/self", "/tmp", "/dev/shm", "/home"} {
		fd, err := openSourceRejectionReceiptDir(dir)
		if err == nil {
			unix.Close(fd)
			t.Fatalf("unsafe receipt directory %q accepted", dir)
		}
	}
	if !transientReceiptFilesystem(unix.TMPFS_MAGIC) || !transientReceiptFilesystem(unix.RAMFS_MAGIC) {
		t.Fatal("memory-backed receipt filesystem was accepted")
	}
}

func TestSourceRejectionReceiptPersistence(t *testing.T) {
	if os.Getenv("BOOK_SOURCE_RECEIPT_TEST") != "1" {
		t.Skip("trusted persistent receipt directory required")
	}
	dir := os.Getenv("BOOK_SOURCE_REJECTION_RECEIPTS")
	want := sourceRejectionReceipt{StaffID: "synthetic-staff", ChildID: "synthetic-child", RegistrationID: "synthetic-registration", SessionDigest: "synthetic-digest", Language: "bn"}
	path, err := writeSourceRejectionReceipt(dir, want)
	if err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got sourceRejectionReceipt
	if err := json.Unmarshal(contents, &got); err != nil {
		t.Fatal(err)
	}
	if got.StaffID != want.StaffID || got.ChildID != want.ChildID || got.RegistrationID != want.RegistrationID || got.SessionDigest != want.SessionDigest || got.Language != want.Language || got.DirectoryDevice == 0 || got.DirectoryInode == 0 {
		t.Fatal("retained fixture receipt differs from input or lacks directory identity")
	}
	dirFD, err := openSourceRejectionReceiptDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(dirFD)
	var opened unix.Stat_t
	if err := unix.Fstat(dirFD, &opened); err != nil || got.DirectoryDevice != uint64(opened.Dev) || got.DirectoryInode != opened.Ino {
		t.Fatalf("receipt does not identify the opened directory: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("fixture receipt permissions are not private: %v", err)
	}
	t.Logf("retained synthetic receipt=%s directory_device=%d directory_inode=%d", path, got.DirectoryDevice, got.DirectoryInode)
}

func TestSourceRejectionReceiptWriteFailure(t *testing.T) {
	if os.Getenv("BOOK_SOURCE_RECEIPT_TEST") != "1" {
		t.Skip("trusted persistent receipt directory required")
	}
	if os.Geteuid() == 0 {
		t.Skip("write permission control requires a non-root runner")
	}
	dir := filepath.Join(os.Getenv("BOOK_SOURCE_REJECTION_RECEIPTS"), "readonly")
	if _, err := writeSourceRejectionReceipt(dir, sourceRejectionReceipt{ChildID: "synthetic-child"}); !errors.Is(err, unix.EACCES) {
		t.Fatalf("read-only directory did not reject receipt creation: %v", err)
	}
}

func TestSourceRejectionReceiptSyncFailures(t *testing.T) {
	if os.Getenv("BOOK_SOURCE_RECEIPT_TEST") != "1" {
		t.Skip("trusted persistent receipt directory required")
	}
	dir := os.Getenv("BOOK_SOURCE_REJECTION_RECEIPTS")
	sentinel := errors.New("synthetic sync failure")
	for _, tc := range []struct {
		name     string
		fileSync func(*os.File) error
		dirSync  func(int) error
	}{
		{"file", func(*os.File) error { return sentinel }, unix.Fsync},
		{"directory", func(file *os.File) error { return file.Sync() }, func(int) error { return sentinel }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := writeSourceRejectionReceiptWithSync(dir, sourceRejectionReceipt{ChildID: "synthetic-sync-control"}, tc.fileSync, tc.dirSync)
			if !errors.Is(err, sentinel) {
				t.Fatalf("sync failure was not propagated: %v", err)
			}
		})
	}
}

func writeSourceRejectionReceipt(dir string, receipt sourceRejectionReceipt) (string, error) {
	return writeSourceRejectionReceiptWithSync(dir, receipt, func(file *os.File) error { return file.Sync() }, unix.Fsync)
}

func writeSourceRejectionReceiptWithSync(dir string, receipt sourceRejectionReceipt, fileSync func(*os.File) error, dirSync func(int) error) (string, error) {
	dirFD, err := openSourceRejectionReceiptDir(dir)
	if err != nil {
		return "", err
	}
	defer unix.Close(dirFD)
	var directoryStat unix.Stat_t
	if err := unix.Fstat(dirFD, &directoryStat); err != nil {
		return "", fmt.Errorf("inspect pinned receipt directory: %w", err)
	}
	receipt.DirectoryDevice = uint64(directoryStat.Dev)
	receipt.DirectoryInode = directoryStat.Ino
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", fmt.Errorf("create receipt identifier: %w", err)
	}
	name := "source-rejection-" + hex.EncodeToString(id) + ".json"
	fileFD, err := unix.Openat(dirFD, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return "", fmt.Errorf("create fixture receipt: %w", err)
	}
	file := os.NewFile(uintptr(fileFD), name)
	defer file.Close()
	if err := json.NewEncoder(file).Encode(receipt); err != nil {
		return "", fmt.Errorf("write fixture receipt: %w", err)
	}
	if err := fileSync(file); err != nil {
		return "", fmt.Errorf("sync fixture receipt: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close fixture receipt: %w", err)
	}
	if err := dirSync(dirFD); err != nil {
		return "", fmt.Errorf("sync receipt directory: %w", err)
	}
	return filepath.Join(dir, name), nil
}

func openSourceRejectionReceiptDir(dir string) (int, error) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || dir == "/" {
		return -1, errors.New("clean absolute private receipt directory required")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return -1, fmt.Errorf("open filesystem root: %w", err)
	}
	parts := strings.Split(strings.TrimPrefix(dir, "/"), "/")
	for i, part := range parts {
		next, err := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		unix.Close(fd)
		if err != nil {
			return -1, fmt.Errorf("open trusted receipt directory: %w", err)
		}
		fd = next
		var stat unix.Stat_t
		if err := unix.Fstat(fd, &stat); err != nil {
			unix.Close(fd)
			return -1, fmt.Errorf("inspect receipt directory: %w", err)
		}
		uid := uint32(os.Geteuid())
		if (stat.Uid != 0 && stat.Uid != uid) || stat.Mode&0022 != 0 || (i == len(parts)-1 && (stat.Uid != uid || stat.Mode&0077 != 0)) {
			unix.Close(fd)
			return -1, errors.New("receipt directory path is not trusted and private")
		}
	}
	var fs unix.Statfs_t
	if err := unix.Fstatfs(fd, &fs); err != nil {
		unix.Close(fd)
		return -1, fmt.Errorf("inspect receipt filesystem: %w", err)
	}
	if transientReceiptFilesystem(fs.Type) {
		unix.Close(fd)
		return -1, errors.New("fixture receipt requires persistent storage")
	}
	return fd, nil
}

func transientReceiptFilesystem(fsType int64) bool {
	return fsType == unix.TMPFS_MAGIC || fsType == unix.RAMFS_MAGIC
}
