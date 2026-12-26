package routes

func Routes(r Router) {
	r.Use(authMiddleware)
	r.With(RequireAuth).Get("/admin", admin)
	r.Use(middleware.Logger)
	r.Handle("/login", loginHandler)
}
