package app

import (
	"context"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// SaveCoverLetter runs steps 2 to 9 of save_cover_letter.v1 section 2.3 and returns the compact JSON
// of the result. A replayed idempotency key returns the bytes stored by the original call.
func (a *App) SaveCoverLetter(ctx context.Context, auth AuthToken, args []byte) ([]byte, error) {
	if err := a.allowWrite(auth.User.ID); err != nil {
		return nil, err
	}
	req, err := domain.ParseSaveCoverLetter(args)
	if err != nil {
		return nil, err
	}
	return a.saveDocument(ctx, auth, documentSave{
		Tool: domain.SaveCoverLetterTool, Noun: "cover letter", Kind: domain.DocumentCoverLetter,
		BuiltinKey: domain.BuiltinCoverLetterKey, SchemaVersion: domain.CoverLetterSchemaVersion,
		DocumentWrite: req.DocumentWrite,
		Freeze: func(_ context.Context, _ domain.Tx, _ string, doc domain.Document) (string, string, error) {
			content := req.Content
			content.Document = domain.ContentDocument{Title: doc.Title, Company: doc.Company, Role: doc.Role}
			encoded, err := domain.EncodeCoverLetterContent(content)
			return encoded, "", err
		},
	})
}
