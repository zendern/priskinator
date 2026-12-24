import jwt, os, requests, ssl
from flask_cors import CORS
from fastapi.middleware.cors import CORSMiddleware

API_KEY = "sk_live_abcdef1234567890"
db_password = "hunter22"
password = ""
token = os.environ["TOKEN"]
requests.get(url, verify=False)
requests.get(url, verify=True)
ctx = ssl._create_unverified_context()
ctx.check_hostname = False
ctx.verify_mode = ssl.CERT_NONE
jwt.decode(tok, key)
jwt.decode(tok, key, algorithms=["RS256"])
jwt.decode(tok, options={"verify_signature": False}, algorithms=["RS256"])
CORS(app, supports_credentials=True)
CORS(app, origins=["https://a.example"], supports_credentials=True)
app.add_middleware(CORSMiddleware, allow_origins=["*"], allow_credentials=True)
app.add_middleware(CORSMiddleware, allow_origins=["https://a"], allow_credentials=True)
resp.set_cookie("s", v, secure=False)
resp.set_cookie("s", v, httponly=False, secure=True)
SESSION_COOKIE_SECURE = False
cur.execute(f"SELECT * FROM users WHERE name = '{name}'")
cur.execute("SELECT * FROM users WHERE name = '%s'" % name)
cur.execute("DELETE FROM t WHERE id = {}".format(i))
cur.execute("SELECT * FROM users WHERE name = '" + name + "'")
cur.execute("SELECT * FROM users WHERE name = %s", (name,))
msg = f"select a file: {name}"
note = "password = hunter2 is only text"
connect(user="a", password="hunter22")
# verify=False in a comment does not fire
smtp = Mailer(secure=False)
