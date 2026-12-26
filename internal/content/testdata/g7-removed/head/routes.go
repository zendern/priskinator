package routes

func Routes(r Router) {
	r.Use(middleware.Logger)
	r.With(RequireAuth).Get("/admin", adminV2)
}
