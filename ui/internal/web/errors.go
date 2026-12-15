package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
)

func isJSONRequest(r *http.Request) bool {
	return strings.HasPrefix(r.Header.Get("Content-Type"), "application/json")
}

// apiFail renvoie du JSON aux scripts et une page d'erreur lisible aux
// formulaires HTML. Les formulaires de l'UI postent en form-urlencoded sur les
// endpoints /api/v1 : ils ne doivent jamais afficher du JSON brut.
func apiFail(w http.ResponseWriter, r *http.Request, isJSON bool, back string, err error) {
	apiFailStatus(w, r, isJSON, back, http.StatusBadRequest, err)
}

func apiFailStatus(w http.ResponseWriter, r *http.Request, isJSON bool, back string, code int, err error) {
	if errors.Is(err, errConfirmationRequired) {
		code = http.StatusConflict
	}
	lang := langFromRequest(r)
	if r.Method == http.MethodPost && !isJSON {
		renderStatus(w, r, "error.html", struct {
			Message string
			Back    string
		}{Message: i18n.Localize(lang, err), Back: back}, code)
		return
	}
	jsonError(w, errors.New(i18n.Localize(lang, err)), code)
}
