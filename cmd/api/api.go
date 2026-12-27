package api

import (
	"github.com/spf13/cobra"

	"github.com/alfredokang/app-notalivre-backend/shared/config"
	"github.com/alfredokang/app-notalivre-backend/shared/database/postgres"
	"github.com/alfredokang/app-notalivre-backend/shared/logger"
	"github.com/alfredokang/app-notalivre-backend/shared/server"
)

// Api sobe o servidor HTTP.
var Api = &cobra.Command{
	Use:   "api",
	Short: "Sobe a API HTTP",
	Run: func(_ *cobra.Command, _ []string) {
		fatal(config.StartConfig())
		fatal(logger.InitLogger())

		db, err := postgres.GetConnection()
		fatal(err)
		defer postgres.CloseConnection()

		srv, err := server.NewServer(db)
		fatal(err)
		fatal(srv.Start())
	},
}
