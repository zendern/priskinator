jwt.verify(token, key);
app.use(cors({ origin: "*", credentials: true }));
https.get({ rejectUnauthorized: false });
res.cookie("s", v, { secure: false });
db.query("DELETE FROM t WHERE id = " + id);
