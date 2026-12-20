package console

import (
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const installTokenName = "install-access.token"

// The first-deployment credential is local to the private install directory.
// It never enters a URL, response, log, Git file, or an application account.
func readInstallToken(dir string) (string, error) {
	p := filepath.Join(dir, installTokenName)
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 128 {
		return "", errors.New("invalid private installation access file")
	}
	b, err := os.ReadFile(p)
	token := strings.TrimSuffix(string(b), "\n")
	decoded, decodeErr := base64.RawURLEncoding.DecodeString(token)
	if err != nil || decodeErr != nil || len(decoded) != 32 || len(token) != 43 {
		return "", errors.New("invalid installation access credential")
	}
	return token, nil
}

func ensureInstallToken(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return errors.New("installation access requires a private directory")
	}
	if _, err = os.Lstat(filepath.Join(dir, installTokenName)); err == nil {
		_, err = readInstallToken(dir)
		return err
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, installTokenName), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		_, err = readInstallToken(dir)
		return err
	}
	if err != nil {
		return err
	}
	_, writeErr := f.WriteString(secret() + "\n")
	syncErr := f.Sync()
	closeErr := f.Close()
	return errors.Join(writeErr, syncErr, closeErr)
}

func (h *installer) authorizeBootstrap(w http.ResponseWriter, r *http.Request, v installView) bool {
	token, err := readInstallToken(h.dir)
	if err != nil {
		v.render(w, 503, "access", "安装访问配置未就绪，请管理员检查私有安装目录；不要删除数据库或安装锁。")
		return false
	}
	user, password, ok := r.BasicAuth()
	if !ok || !same(digest(user), digest("install")) || !same(digest(password), digest(token)) {
		w.Header().Set("WWW-Authenticate", `Basic realm="YKGO first installation", charset="UTF-8"`)
		v.render(w, 401, "access", "首次安装需要专用安装口令；这不是后台管理员密码。")
		return false
	}
	return true
}
