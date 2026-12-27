package main

import (
	"context"
	_ "embed"
	"errors"
	"time"

	appkit "github.com/SORNISITH/app-kit"
	authapi "github.com/SORNISITH/auth-api"
	carddesignapi "github.com/SORNISITH/card-design-api"
	dbtable "github.com/SORNISITH/db-table"
	fileapi "github.com/SORNISITH/file-api"
	importapi "github.com/SORNISITH/import-api"
	khqrapi "github.com/SORNISITH/khqr-api"
	printapi "github.com/SORNISITH/print-api"
)

//go:embed app.config
var settingsFile []byte

// app [Private]: the connected modules.
type app struct {
	*appkit.Kit
	files  *fileapi.Module
	prints *printapi.Module
	events dbtable.Table[Event]
	guests dbtable.Table[Guest]
	cards  *carddesignapi.Module
	lists  *importapi.Module
	khqr   *khqrapi.Module // nil = premium only from the studio
	price  int64           // of premium, in cents

	counts      dbtable.Table[Count]
	triesPerDay int64
}

// newApp [Private]: connects every module, settings come from .env.
func newApp() (*app, error) {
	a := &app{}
	var err error
	if a.Kit, err = appkit.New(appkit.Config{
		Name: "My invitations", Welcome: "/events", OnDelete: a.deleteUserData, Settings: settingsFile,
		Uploads: []string{"/api/files", "/api/print/"}, Hide: []string{"/i/", "/in/", "/door/"}, // the code of a guest is secret
	}); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := a.connect(ctx); err != nil {
		return nil, errors.Join(err, a.Close(ctx))
	}
	return a, nil
}

// connect [Private]: starts the modules of this app and mounts their routes.
func (a *app) connect(ctx context.Context) error {
	db, dialect := a.DB.DB, string(a.DB.Dialect)
	files := fileapi.Config{Router: a.Router, Auth: a.Auth, DB: db, Dialect: dialect, Store: a.Store, MaxSize: 20 << 20, DisableUI: true,
		FilesOf: func(ctx context.Context, id string) int {
			if a.designer(id) {
				return 10000
			}
			// Free accounts are not a place to store files.
			if paid, err := a.events.Find(ctx, "WHERE user_id = ? AND premium = ?", id, true); err == nil && len(paid) > 0 {
				return 200
			}
			return 30
		},
		Types: []string{"image/jpeg", "image/png", "image/gif", "image/webp", "image/svg+xml", "video/mp4", "video/webm", "audio/mpeg"}}
	if err := a.Settings.Read("file-api", &files, "MaxSize", "MaxFiles"); err != nil {
		return err
	}
	a.files = fileapi.New(files)
	if err := a.files.Init(); err != nil {
		return err
	}
	if err := a.openInvites(ctx); err != nil {
		return err
	}
	if err := a.openPlans(ctx); err != nil {
		return err
	}
	if err := a.openShop(a.Store); err != nil {
		return err
	}
	a.Jobs.Every("clean print files", 24*time.Hour, func(ctx context.Context) error {
		_, err := a.prints.Clean(ctx, 60*24*time.Hour)
		return err
	})
	return a.Start(a.files, a.printFiles)
}

// deleteUserData [Private]: deletes the events, guests and files of an account.
func (a *app) deleteUserData(ctx context.Context, user authapi.User) error {
	events, err := a.events.Find(ctx, "WHERE user_id = ?", user.ID)
	for _, e := range events {
		err = errors.Join(err, a.deleteEvent(ctx, e.ID))
	}
	files, listError := a.files.List(ctx, user.ID)
	err = errors.Join(err, listError)
	for _, f := range files {
		err = errors.Join(err, a.files.Delete(ctx, f.ID))
	}
	for _, e := range events {
		if e.Premium {
			a.dropFiles(ctx, user.ID, e)
		}
	}
	return err
}
