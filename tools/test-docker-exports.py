"""Run beside the isolated MinDoc container, sharing only its loopback network."""
import http.cookiejar
import io
import json
import pathlib
import sys
import time
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET
import zipfile

base = "http://127.0.0.1:8181"
client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))


def request(path, **form):
    data = urllib.parse.urlencode(form).encode() if form else None
    with client.open(base + path, data, timeout=15) as response:
        assert response.status == 200 and response.url == base + path, response.url
        return response.read()


request("/login")
login = json.loads(request("/login", account="admin", password="123456"))
assert login["errcode"] == 0, login["errcode"]
request("/manager")
assert b"markdown.js" in request("/api/mindoc/edit/1")
assert b"v230-draft" in request("/api/mindoc/content/1")
with zipfile.ZipFile(io.BytesIO(request("/export/mindoc?output=markdown"))) as archive:
    assert any(b"v230-draft" in archive.read(n) for n in archive.namelist() if n.endswith(".md"))

# First request schedules the four conversions. Restarts must reuse the published files.
for fmt, signature in (("pdf", b"%PDF-"), ("mobi", b"BOOKMOBI"), ("epub", b"PK"), ("docx", b"PK")):
    deadline = time.monotonic() + 120
    while True:
        body = request("/export/mindoc?output=" + fmt)
        offset = 60 if fmt == "mobi" else 0
        if body.startswith(signature, offset):
            break
        assert sys.argv[1] == "1" and fmt == "pdf" and time.monotonic() < deadline, (fmt, body[:100])
        time.sleep(1)
    path = pathlib.Path("/results/book." + fmt)
    if sys.argv[1] == "1":
        path.write_bytes(body)
    else:
        assert path.read_bytes() == body, fmt
    print("verified", fmt, len(body))

with zipfile.ZipFile("/results/book.epub") as epub:
    assert "中文正文" in epub.read("1.html").decode()
    assert "章节测试" in epub.read("toc.ncx").decode()
    assert any(n.startswith("Images/") and n.endswith(".jpg") for n in epub.namelist())
with zipfile.ZipFile("/results/book.docx") as docx:
    content = ET.fromstring(docx.read("word/document.xml"))
    assert "中文正文" in "".join(content.itertext())
    assert any(n.startswith("word/media/") for n in docx.namelist())
