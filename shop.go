package main

import (
	"context"
	"errors"
	"io"

	appkit "github.com/SORNISITH/app-kit"
	fileapi "github.com/SORNISITH/file-api"
	printapi "github.com/SORNISITH/print-api"
	printui "github.com/SORNISITH/print-ui"
)

// printFiles [Private]: keeps the files of print orders apart from the public images.
type printFiles struct{ fileapi.Store }

// Save [Public]: saves a file.
func (s printFiles) Save(ctx context.Context, id string, content io.Reader) error {
	return s.Store.Save(ctx, "print-"+id, content)
}

// Open [Public]: reads a file.
func (s printFiles) Open(ctx context.Context, id string) (io.ReadCloser, error) {
	return s.Store.Open(ctx, "print-"+id)
}

// Delete [Public]: deletes a file.
func (s printFiles) Delete(ctx context.Context, id string) error {
	return s.Store.Delete(ctx, "print-"+id)
}

// openShop [Private]: print orders for cards, on /print and /print/admin; change the prices here.
func (a *app) openShop(store fileapi.Store) error {
	page := printui.Config{Title: a.Name}
	prints := printapi.Config{
		Router: a.Router, DB: a.DB.DB, Dialect: string(a.DB.Dialect), Store: printFiles{store}, Admin: a.Perms.Require("print", "manage"),
		Products: printapi.DefaultProducts(), Currency: appkit.EnvOr("PRINT_CURRENCY", "USD"),
	}
	if err := errors.Join(
		a.Settings.Read("print-ui", &page, "Title", "Theme", "Scale", "Lang", "Texts"),
		a.Settings.Read("print-api", &prints, "RushPercent", "RushDays"),
	); err != nil {
		return err
	}
	prints.UI = printui.New(page)
	a.prints = printapi.New(prints)
	return a.prints.Init()
}

// printFiles [Private]: returns the names of the print files in the storage, for the backup.
func (a *app) printFiles(ctx context.Context) ([]string, error) {
	ids, err := a.prints.Files(ctx)
	for i := range ids {
		ids[i] = "print-" + ids[i]
	}
	return ids, err
}
