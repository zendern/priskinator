import jwt from "jsonwebtoken";
https.request({ host: "a", rejectUnauthorized: false });
https.request({ host: "a", rejectUnauthorized: true });
process.env.NODE_TLS_REJECT_UNAUTHORIZED = "0";
jwt.verify(token, key);
jwt.verify(token, key, { algorithms: ["RS256"] });
await jwtVerify(token, key);
app.use(cors({ origin: "*", credentials: true }));
app.use(cors({ origin: true, credentials: true }));
app.use(cors({ origin: "https://a.example", credentials: true }));
res.cookie("s", v, { secure: false, httpOnly: true });
app.use(session({ cookie: { httpOnly: false } }));
nodemailer.createTransport({ host: "smtp", secure: false });
db.query(`SELECT * FROM users WHERE name = '${name}'`);
db.query("SELECT * FROM users WHERE name = '" + name + "'");
db.query("SELECT * FROM users WHERE name = $1", [name]);
const msg = `select a file: ${name}`;
const fixed = `SELECT * FROM users`;
// rejectUnauthorized: false in a comment does not fire
