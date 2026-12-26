app.get("/admin", handler);
app.use(express.json());
class Admin {}
const routes = [{ path: "admin", component: X, canActivate: [AuthGuard] }];
