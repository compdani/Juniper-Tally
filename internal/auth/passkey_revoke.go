package auth

import (
	"errors"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// DeleteAllPasskeysTx removes every registered passkey and every pending
// passkey ceremony of user. Call it inside the transaction that resets or
// revokes the account's credentials so a credential registered by a previous
// holder of the account (or before a 2FA reset) cannot sign in again.
//
// Passkeys are deleted record by record so the passkey_removed security event
// hook still fires for each one.
func DeleteAllPasskeysTx(tx core.App, user *core.Record) error {
	if tx == nil || user == nil || user.Collection() == nil {
		return errors.New("auth: a user record is required to revoke passkeys")
	}
	filter := dbx.HashExp{
		"collectionRef": user.Collection().Id,
		"recordRef":     user.Id,
	}
	for _, collection := range []string{core.CollectionNamePasskeys, core.CollectionNamePasskeySessions} {
		if _, err := tx.FindCachedCollectionByNameOrId(collection); err != nil {
			// The collection is part of the PocketBase system schema; a
			// missing collection means there is nothing to revoke.
			continue
		}
		records, err := tx.FindAllRecords(collection, filter)
		if err != nil {
			return err
		}
		for _, record := range records {
			if err := tx.Delete(record); err != nil {
				return err
			}
		}
	}
	return nil
}
