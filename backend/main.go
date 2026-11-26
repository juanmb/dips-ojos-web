package main

import (
	"emoons-web/db"
	"emoons-web/handlers"
	"emoons-web/middleware"
	"emoons-web/models"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

const (
	devJWTSecret     = "dev-secret-change-in-production"
	devAdminPassword = "admin"
)

// Placeholder values published in this public repo; unusable as real secrets.
var publicPlaceholders = map[string]bool{
	devJWTSecret:              true,
	devAdminPassword:          true,
	"dev-secret-change-me":    true,
	"change-me-in-production": true,
	"your-secret-key":         true,
	"your-secure-password":    true,
}

func validateSecrets(prod bool, jwtSecret, adminPassword string) error {
	if !prod {
		return nil
	}
	if jwtSecret == "" || adminPassword == "" {
		return errors.New("JWT_SECRET and ADMIN_PASSWORD must be set in release mode (GIN_MODE=release)")
	}
	if publicPlaceholders[jwtSecret] || publicPlaceholders[adminPassword] {
		return errors.New("JWT_SECRET and ADMIN_PASSWORD must not use the placeholder values from this repo")
	}
	return nil
}

func main() {
	// Configuration
	dbPath := getEnv("DATABASE_PATH", "../db/transit_analysis.db")
	csvPath := getEnv("TRANSITS_CSV_PATH", "../plots/transits.csv")
	plotsDir := getEnv("PLOTS_DIR", "../plots")
	frontendDir := getEnv("FRONTEND_DIR", "")
	port := getEnv("PORT", "8080")
	adminUsername := getEnv("ADMIN_USERNAME", "admin")
	adminPassword := os.Getenv("ADMIN_PASSWORD")
	jwtSecret := os.Getenv("JWT_SECRET")

	if err := validateSecrets(gin.Mode() == gin.ReleaseMode, jwtSecret, adminPassword); err != nil {
		log.Fatalf("Refusing to start: %v", err)
	}
	if jwtSecret == "" {
		log.Printf("WARNING: JWT_SECRET not set, using insecure development default")
		jwtSecret = devJWTSecret
	}
	if adminPassword == "" {
		log.Printf("WARNING: ADMIN_PASSWORD not set, using insecure development default %q", devAdminPassword)
		adminPassword = devAdminPassword
	}
	middleware.SetJWTSecret(jwtSecret)

	// Connect to database
	if err := db.Connect(dbPath); err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}
	defer db.Close()

	// Run migrations
	if err := db.RunMigrations(); err != nil {
		log.Fatalf("Failed to run migrations: %v", err)
	}

	// Ensure admin user exists
	if err := models.EnsureAdminUser(adminUsername, adminPassword); err != nil {
		log.Fatalf("Failed to ensure admin user: %v", err)
	}

	// Load curves from CSV
	curvesCsvPath := getEnv("CURVES_CSV_PATH", "../plots/curves.csv")
	if err := models.LoadCurvesFromCSV(curvesCsvPath); err != nil {
		log.Printf("Warning: Failed to load curves CSV: %v", err)
	}

	// Load transit data from CSV
	if err := models.LoadTransitsFromCSV(csvPath); err != nil {
		log.Printf("Warning: Failed to load transits CSV: %v", err)
	} else {
		log.Printf("Loaded transits for %d files", len(models.GetAllFiles()))
	}

	// Setup Gin router
	r := gin.Default()

	// CORS configuration
	r.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"http://localhost:5173", "http://localhost:3000"},
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
	}))

	// Serve static plot images
	r.Static("/plots", plotsDir)

	// Health check
	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	// Public routes
	r.POST("/api/auth/login", handlers.Login)

	// Protected routes
	api := r.Group("/api")
	api.Use(middleware.AuthRequired())
	{
		// Auth
		api.GET("/auth/me", handlers.GetMe)
		api.POST("/auth/logout", handlers.Logout)

		// Curves
		api.GET("/curves", handlers.GetCurves)
		api.GET("/curves/:id", handlers.GetCurve)
		api.GET("/curves/:id/transits", handlers.GetCurveTransits)

		// Transits
		api.GET("/transits/:file", handlers.GetTransitsByFile)
		api.GET("/transits/:file/:index", handlers.GetTransit)

		// Classifications
		api.GET("/transits/:file/:index/classify", handlers.GetClassification)
		api.POST("/transits/:file/:index/classify", handlers.SaveClassification)
		api.DELETE("/curves/:id/classifications", handlers.DeleteCurveClassifications)

		// Stats
		api.GET("/stats", handlers.GetStats)

		// Admin routes
		admin := api.Group("/admin")
		admin.Use(middleware.AdminRequired())
		{
			admin.GET("/users", handlers.ListUsers)
			admin.POST("/users", handlers.CreateUser)
			admin.PUT("/users/:id", handlers.UpdateUser)
			admin.DELETE("/users/:id", handlers.DeleteUser)
			admin.GET("/users/:id/stats", handlers.GetUserStats)
			admin.GET("/users/:id/export", handlers.ExportUserClassifications)
			admin.GET("/db/download", handlers.DownloadDatabase)
		}
	}

	// Serve frontend static files (for production)
	if frontendDir != "" {
		r.Static("/assets", frontendDir+"/assets")
		r.Static("/docs", frontendDir+"/docs")
		r.StaticFile("/favicon.ico", frontendDir+"/favicon.ico")
		r.StaticFile("/logo.jpg", frontendDir+"/logo.jpg")
		r.StaticFile("/login-bg.png", frontendDir+"/login-bg.png")
		r.StaticFile("/logo_uniovi.png", frontendDir+"/logo_uniovi.png")
		r.StaticFile("/logo_ictea.png", frontendDir+"/logo_ictea.png")
		r.StaticFile("/logo_omega.png", frontendDir+"/logo_omega.png")

		// SPA fallback: serve index.html for non-API, non-static routes
		r.NoRoute(func(c *gin.Context) {
			path := c.Request.URL.Path
			if !strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/plots/") && !strings.HasPrefix(path, "/docs/") {
				c.File(frontendDir + "/index.html")
				return
			}
			c.JSON(http.StatusNotFound, gin.H{"error": "Not found"})
		})
	}

	log.Printf("Starting server on port %s", port)
	if err := r.Run(":" + port); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}
