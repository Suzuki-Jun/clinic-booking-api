package http

import (
	"errors"
	"net/http"
	"strings"

	domainauth "clinic-booking-api/internal/domain/auth"
	"github.com/gin-gonic/gin"
)

const authIdentityContextKey = "auth_identity"

// RequireAdmin は Bearer トークンを検証し、管理者（role=admin）のみ後続ハンドラーを実行させるミドルウェア。
func RequireAdmin(verifier domainauth.TokenVerifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		if verifier == nil {
			writeError(c, http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "認証機能が初期化されていません")
			c.Abort()
			return
		}

		token, ok := extractBearerToken(c.GetHeader("Authorization"))
		if !ok {
			writeError(c, http.StatusUnauthorized, "UNAUTHORIZED", domainauth.ErrMissingToken.Error())
			c.Abort()
			return
		}

		identity, err := verifier.Verify(c.Request.Context(), token)
		if err != nil {
			switch {
			case errors.Is(err, domainauth.ErrMissingToken):
				writeError(c, http.StatusUnauthorized, "UNAUTHORIZED", domainauth.ErrMissingToken.Error())
			case errors.Is(err, domainauth.ErrInvalidToken), errors.Is(err, domainauth.ErrInvalidIdentity):
				writeError(c, http.StatusUnauthorized, "UNAUTHORIZED", domainauth.ErrInvalidToken.Error())
			default:
				_ = c.Error(err)
				writeError(c, http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "認証の検証中にエラーが発生しました")
			}
			c.Abort()
			return
		}

		if !identity.IsAdmin() {
			writeError(c, http.StatusForbidden, "FORBIDDEN", domainauth.ErrForbidden.Error())
			c.Abort()
			return
		}

		c.Set(authIdentityContextKey, identity)
		c.Next()
	}
}

// IdentityFromContext は認証ミドルウェアが格納した Identity を取り出す。
func IdentityFromContext(c *gin.Context) (domainauth.Identity, bool) {
	v, exists := c.Get(authIdentityContextKey)
	if !exists {
		return domainauth.Identity{}, false
	}
	id, ok := v.(domainauth.Identity)
	return id, ok
}

func extractBearerToken(header string) (string, bool) {
	scheme, token, found := strings.Cut(strings.TrimSpace(header), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	trimmedToken := strings.TrimSpace(token)
	if trimmedToken == "" {
		return "", false
	}
	return trimmedToken, true
}
