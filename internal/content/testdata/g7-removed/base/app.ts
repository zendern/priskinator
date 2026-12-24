app.get("/admin", requireAuth, handler);
app.use(express.json());
@UseGuards(AuthGuard("jwt"))
class Admin {}
const routes = [{ path: "admin", component: X, canActivate: [AuthGuard] }];
