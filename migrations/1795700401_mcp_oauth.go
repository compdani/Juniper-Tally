package migrations

import (
	"crypto/rand"
	"encoding/hex"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		client := core.NewBaseCollection("ll_oauth_clients")
		client.Fields.Add(
			&core.TextField{Name: "name", Required: true, Max: 100},
			&core.JSONField{Name: "redirect_uris", Required: true, MaxSize: 8192},
			&core.AutodateField{Name: "created", OnCreate: true},
		)
		if err := app.Save(client); err != nil {
			return err
		}
		for _, name := range []string{"ll_oauth_auth_codes", "ll_oauth_access_tokens", "ll_oauth_refresh_tokens", "ll_oauth_pkce"} {
			col := core.NewBaseCollection(name)
			col.Fields.Add(
				&core.TextField{Name: "signature_hash", Required: true, Min: 64, Max: 64, Hidden: true},
				singleRelation("client", client.Id, true),
				&core.TextField{Name: "grant_id", Required: true, Max: 64},
				&core.TextField{Name: "user_id", Required: true, Max: 64},
				&core.JSONField{Name: "session", Required: true, MaxSize: 16384, Hidden: true},
				&core.BoolField{Name: "inactive"},
				&core.DateField{Name: "expires_at", Required: true},
				&core.AutodateField{Name: "created", OnCreate: true},
			)
			col.AddIndex("idx_"+name+"_signature", true, "`signature_hash`", "")
			col.AddIndex("idx_"+name+"_grant", false, "`grant_id`", "")
			col.AddIndex("idx_"+name+"_user", false, "`user_id`, `inactive`, `expires_at`", "")
			if err := app.Save(col); err != nil {
				return err
			}
		}
		consents := core.NewBaseCollection("ll_oauth_consents")
		consents.Fields.Add(
			&core.TextField{Name: "nonce_hash", Required: true, Min: 64, Max: 64, Hidden: true},
			&core.TextField{Name: "request_hash", Required: true, Min: 64, Max: 64, Hidden: true},
			&core.TextField{Name: "user_id", Required: true, Max: 64},
			&core.DateField{Name: "expires_at", Required: true},
		)
		consents.AddIndex("idx_ll_oauth_consents_nonce", true, "`nonce_hash`", "")
		if err := app.Save(consents); err != nil {
			return err
		}
		keys := core.NewBaseCollection("ll_oauth_keys")
		keys.Fields.Add(&core.TextField{Name: "secret", Required: true, Min: 64, Max: 64, Hidden: true})
		if err := app.Save(keys); err != nil {
			return err
		}
		var secret [32]byte
		if _, err := rand.Read(secret[:]); err != nil {
			return err
		}
		rec := core.NewRecord(keys)
		rec.Set("id", "mcpoauthsecret0")
		rec.Set("secret", hex.EncodeToString(secret[:]))
		return app.Save(rec)
	}, func(app core.App) error {
		for _, name := range []string{"ll_oauth_pkce", "ll_oauth_refresh_tokens", "ll_oauth_access_tokens", "ll_oauth_auth_codes", "ll_oauth_clients", "ll_oauth_consents", "ll_oauth_keys"} {
			col, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			if err := app.Delete(col); err != nil {
				return err
			}
		}
		return nil
	})
}
