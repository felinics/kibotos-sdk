from __future__ import annotations

import hashlib
import io
import pathlib
from collections.abc import Callable, Iterator
from typing import Any

import pytest

from kibotos import (
    APIConnectionError,
    CapabilityUnavailableError,
    ConflictError,
    KibotosError,
    NotFoundError,
    StorageFullError,
)

from ..fake import (
    FILESYSTEM,
    Fake,
    NoAnswer,
    Reply,
    Request,
    Stream,
    file_failure,
    rpc_failure,
)
from .tools import workspace_for

FILES = "/v1/files"
UPLOAD = "/v1/uploads/00000000000000ff"


def no_answer(_: Request) -> Reply:
    raise NoAnswer


def written(content: bytes) -> dict[str, object]:
    digest = hashlib.sha256(content).hexdigest()
    return {"path": "/a", "size_bytes": len(content), "sha256": digest}


class Uploads:
    """Resumable uploads as the contract describes them. ``cuts`` breaks connections."""

    def __init__(self, fake: Fake, *cuts: Callable[[bytes], int | None] | None) -> None:
        self.content = b""
        self.complete = False
        self.cuts = list(cuts)
        self.offsets: list[int] = []
        fake.always("POST", FILES, self.create)
        fake.always("PATCH", UPLOAD, self.append)
        fake.always("HEAD", UPLOAD, self.state)

    def create(self, request: Request) -> Reply:
        assert request.body == b""
        assert request.headers["upload-complete"] == "?0"
        assert request.headers["upload-draft-interop-version"] == "11"
        return Reply(201, b"", {"location": UPLOAD, "upload-offset": "0"})

    def append(self, request: Request) -> Reply:
        assert request.headers["content-type"] == "application/partial-upload"
        assert request.headers["upload-draft-interop-version"] == "11"
        assert not request.query
        offset = int(request.headers["upload-offset"])
        self.offsets.append(offset)
        if offset != len(self.content):
            body = file_failure("aborted", "conflict")
            return Reply(409, body, {"upload-offset": str(len(self.content))})
        cut = self.cuts.pop(0) if self.cuts else None
        if cut is not None:
            kept = cut(request.body)
            self.content += request.body[:kept]
            self.complete = kept is None and request.headers["upload-complete"] == "?1"
            raise NoAnswer
        self.content += request.body
        if request.headers["upload-complete"] == "?1":
            self.complete = True
            return Reply(200, written(self.content))
        return Reply(204, b"", {"upload-offset": str(len(self.content))})

    def state(self, request: Request) -> Reply:
        headers = {
            "upload-offset": str(len(self.content)),
            "upload-complete": "?1" if self.complete else "?0",
        }
        return Reply(204, b"", headers)


async def test_read(fake: Fake) -> None:
    fake.on("GET", FILES, Reply(200, b"h\xc3\xa9", {"etag": '"1"'}), Reply(200, "é".encode()))
    files = workspace_for(fake).files
    assert await files.read("/a b", user="root") == "hé".encode()
    assert await files.read_text("/a") == "é"
    assert fake.received(FILES, "GET")[0].query == {"path": ["/a b"], "user": ["root"]}
    assert "range" not in fake.received(FILES, "GET")[0].headers


async def test_read_a_part(fake: Fake) -> None:
    part = Reply(206, b"234", {"etag": '"1"', "content-range": "bytes 2-4/10"})
    fake.on("GET", FILES, part, Reply(416, b"", {"content-range": "bytes */10"}))
    files = workspace_for(fake).files
    assert await files.read("/a", offset=2, length=3) == b"234"
    assert await files.read("/a", offset=10) == b""
    ranges = [request.headers["range"] for request in fake.received(FILES, "GET")]
    assert ranges == ["bytes=2-4", "bytes=10-"]


async def test_what_is_known_of_an_open_file(fake: Fake) -> None:
    fake.on(
        "GET",
        FILES,
        Reply(200, b"0123456789", {"etag": '"1"'}),
        Reply(206, b"234", {"etag": '"1"', "content-range": "bytes 2-4/10"}),
        Reply(416, b"", {"etag": '"1"', "content-range": "bytes */10"}),
    )
    files = workspace_for(fake).files
    parts: list[dict[str, Any]] = [{}, {"offset": 2, "length": 3}, {"offset": 10}]
    for part in parts:
        async with files.open("/a", **part) as file:
            assert (file.size, file.etag) == (10, '"1"')


async def test_relative_paths_stay_as_they_are(fake: Fake) -> None:
    fake.on("PUT", FILES, Reply(200, written(b"x")))
    fake.on("GET", FILES, Reply(200, b"x"))
    fake.rpc(f"{FILESYSTEM}/ListDir", Reply(200, {}))
    files = workspace_for(fake).files
    await files.write("notes/../a", b"x")
    await files.read("notes/../a")
    await files.list(".")
    assert fake.received(FILES, "PUT")[0].query["path"] == ["notes/../a"]
    assert fake.received(FILES, "GET")[0].query["path"] == ["notes/../a"]
    assert fake.received(f"{FILESYSTEM}/ListDir")[0].json["path"] == "."


async def test_a_download_that_breaks_off_goes_on(fake: Fake) -> None:
    fake.on(
        "GET",
        FILES,
        Reply(200, b"0123", {"etag": '"1"', "content-length": "10"}, cut=True),
        no_answer,
        Reply(
            206,
            b"45",
            {"etag": '"1"', "content-range": "bytes 4-9/10", "content-length": "6"},
            cut=True,
        ),
        Reply(206, b"6789", {"etag": '"1"', "content-range": "bytes 6-9/10"}),
    )
    async with workspace_for(fake).files.open("/a") as file:
        assert file.size == 10
        assert b"".join([chunk async for chunk in file]) == b"0123456789"
    asked = [request.headers for request in fake.received(FILES, "GET")]
    assert [headers.get("range") for headers in asked] == [
        None,
        "bytes=4-9",
        "bytes=4-9",
        "bytes=6-9",
    ]
    assert [headers.get("if-range") for headers in asked] == [None, '"1"', '"1"', '"1"']


async def test_a_file_that_changes_during_the_download(fake: Fake) -> None:
    fake.on(
        "GET",
        FILES,
        Reply(200, b"0123", {"etag": '"1"', "content-length": "10"}, cut=True),
        Reply(200, b"abcdefghij", {"etag": '"2"'}),
    )
    with pytest.raises(ConflictError) as error:
        await workspace_for(fake).files.read("/a")
    assert error.value.code == "file_changed"


async def test_download(fake: Fake, tmp_path: pathlib.Path) -> None:
    target = tmp_path / "local"
    target.write_bytes(b"old")
    fake.on("GET", FILES, Reply(200, b"new"))
    files = workspace_for(fake, max_retries=0).files
    await files.download("/a", target)
    assert target.read_bytes() == b"new"
    fake.on("GET", FILES, Reply(200, b"half", {"content-length": "9"}, cut=True))
    with pytest.raises(APIConnectionError):
        await files.download("/a", target)
    fake.on("GET", FILES, Reply(404, file_failure("not_found", "not_found")))
    with pytest.raises(NotFoundError):
        await files.download("/a", target)
    assert target.read_bytes() == b"new"
    assert list(tmp_path.iterdir()) == [target]


async def test_write(fake: Fake) -> None:
    fake.on("PUT", FILES, Reply(200, written(b"text")), Reply(200, written(b"\x00")))
    files = workspace_for(fake).files
    result = await files.write("/a", "text", mode=0o644, create_only=True, user="root")
    assert (result.path, result.size_bytes) == ("/a", 4)
    await files.write("/a", b"\x00")
    first, second = fake.received(FILES, "PUT")
    assert first.query == {
        "path": ["/a"],
        "mode": ["0644"],
        "create_only": ["true"],
        "user": ["root"],
    }
    assert first.body == b"text"
    assert first.headers["content-type"] == "application/octet-stream"
    assert second.query == {"path": ["/a"]}


async def test_write_is_repeated_unless_that_could_fail(fake: Fake) -> None:
    fake.on("PUT", FILES, no_answer, Reply(200, written(b"x")), no_answer)
    files = workspace_for(fake).files
    await files.write("/a", b"x")
    with pytest.raises(APIConnectionError):
        await files.write("/a", b"x", create_only=True)


async def test_what_was_written_is_compared(fake: Fake) -> None:
    fake.on("PUT", FILES, Reply(200, written(b"y")))
    with pytest.raises(KibotosError, match="other content"):
        await workspace_for(fake).files.write("/a", b"x")


async def test_upload_a_file(fake: Fake, tmp_path: pathlib.Path) -> None:
    source = tmp_path / "source"
    source.write_bytes(b"0123456789" * 1000)
    fake.on("PUT", FILES, no_answer, Reply(200, written(source.read_bytes())))
    await workspace_for(fake).files.upload(source, "/a")
    assert fake.received(FILES, "PUT")[-1].headers["content-length"] == "10000"


async def test_upload_in_parts(fake: Fake, tmp_path: pathlib.Path) -> None:
    source = tmp_path / "source"
    source.write_bytes(b"0123456789")
    fake.max_request_body_bytes = 4
    uploads = Uploads(fake)
    result = await workspace_for(fake).files.upload(source, "/a", mode="600", user="root")
    assert uploads.content == b"0123456789"
    assert uploads.offsets == [0, 4, 8]
    assert result.size_bytes == 10
    assert fake.received(FILES)[0].headers["upload-length"] == "10"
    assert fake.received(FILES)[0].query == {"path": ["/a"], "mode": ["600"], "user": ["root"]}


async def test_bytes_and_streams_in_parts(fake: Fake) -> None:
    fake.max_request_body_bytes = 4
    files = workspace_for(fake).files

    def pieces() -> Iterator[bytes]:
        yield b"012"
        yield b"3456"
        yield b"7"

    for source in (io.BytesIO(b"01234567"), pieces(), b"01234567"):
        uploads = Uploads(fake)
        await files.upload(source, "/a")
        assert uploads.content == b"01234567"
        assert uploads.offsets == [0, 4]


async def test_a_short_stream_is_one_request(fake: Fake) -> None:
    fake.max_request_body_bytes = 4
    fake.on("PUT", FILES, Reply(200, written(b"0123")), Reply(200, written(b"")))
    files = workspace_for(fake).files
    await files.upload(io.BytesIO(b"0123"), "/a")
    await files.upload(io.BytesIO(b""), "/a")


@pytest.mark.parametrize("kept", [0, 2, 4])
async def test_an_upload_that_breaks_off_goes_on(fake: Fake, kept: int) -> None:
    fake.max_request_body_bytes = 4
    uploads = Uploads(fake, None, lambda body: kept, lambda body: 1)
    await workspace_for(fake).files.upload(b"0123456789", "/a")
    assert uploads.content == b"0123456789"
    assert not fake.received(UPLOAD, "DELETE")


async def test_the_result_of_a_complete_upload_is_asked_for_again(fake: Fake) -> None:
    fake.max_request_body_bytes = 4
    uploads = Uploads(fake, None, lambda body: None)
    result = await workspace_for(fake).files.upload(b"01234567", "/a")
    assert result.size_bytes == 8
    assert uploads.offsets == [0, 4, 8]


async def test_an_upload_that_fails_is_removed(fake: Fake) -> None:
    fake.max_request_body_bytes = 4
    Uploads(fake)
    fake.on("PATCH", UPLOAD, Reply(413, file_failure("resource_exhausted", "storage_full")))
    fake.on("DELETE", UPLOAD, Reply(204))
    with pytest.raises(StorageFullError) as error:
        await workspace_for(fake).files.upload(b"01234567", "/a")
    assert error.value.reason == "storage_full"


async def test_a_directory_that_only_takes_whole_files(
    fake: Fake, monkeypatch: pytest.MonkeyPatch
) -> None:
    refusal = Reply(405, file_failure("unimplemented", "unsupported"))
    monkeypatch.setattr("kibotos._files.MAX_PART_BYTES", 4)
    fake.on("POST", FILES, refusal, refusal)
    fake.on("PUT", FILES, Reply(200, written(b"0123456789")))
    files = workspace_for(fake).files
    await files.upload(io.BytesIO(b"0123456789"), "/a")
    assert fake.received(FILES, "PUT")[0].body == b"0123456789"
    fake.max_request_body_bytes = 4
    with pytest.raises(CapabilityUnavailableError):
        await workspace_for(fake).files.upload(b"0123456789", "/a")


@pytest.mark.parametrize("location", ["", "http://127.0.0.1:1/v1/uploads/00", "/v1/uploads/0?a=b"])
async def test_an_upload_stays_at_the_same_server(fake: Fake, location: str) -> None:
    fake.max_request_body_bytes = 4
    fake.on("POST", FILES, Reply(201, b"", {"location": location}))
    with pytest.raises(KibotosError, match="usable location"):
        await workspace_for(fake).files.upload(b"0123456789", "/a")


async def test_metadata(fake: Fake) -> None:
    entry = {
        "path": "/a",
        "name": "a",
        "type": "ENTRY_TYPE_SYMLINK",
        "sizeBytes": "12",
        "mode": 0o777,
        "modifiedAt": "2026-01-02T03:04:05.123456789Z",
        "uid": 1000,
        "gid": 1000,
        "symlinkTarget": "b",
        "someNewField": 1,
    }
    fake.rpc(f"{FILESYSTEM}/Stat", no_answer, Reply(200, {"entry": entry}))
    fake.rpc(f"{FILESYSTEM}/ListDir", Reply(200, {"entries": [entry]}), Reply(200, {}))
    fake.rpc(f"{FILESYSTEM}/MakeDir", Reply(200, {"entry": {"path": "/d", "type": "NEW"}}))
    fake.rpc(f"{FILESYSTEM}/Move", Reply(200, {"entry": entry}))
    fake.rpc(f"{FILESYSTEM}/Remove", Reply(200, {}))
    files = workspace_for(fake).files
    found = await files.stat("/a")
    assert (found.type, found.size_bytes, found.symlink_target) == ("symlink", 12, "b")
    assert found.modified_at is not None
    assert found.modified_at.isoformat() == "2026-01-02T03:04:05.123456+00:00"
    assert await files.list("/", depth=2, user="root") == [found]
    assert await files.list("/") == []
    assert (await files.make_dir("/d", mode=0o700)).type == "new"
    await files.move("/a", "/b")
    await files.remove("/b")
    listing = fake.received(f"{FILESYSTEM}/ListDir")[0]
    assert listing.json == {"path": "/", "depth": 2, "user": "root"}
    assert fake.received(f"{FILESYSTEM}/MakeDir")[0].json["mode"] == 0o700
    move = fake.received(f"{FILESYSTEM}/Move")[0]
    assert move.json == {"source": "/a", "destination": "/b", "user": ""}


async def test_exists(fake: Fake) -> None:
    fake.rpc(
        f"{FILESYSTEM}/Stat",
        Reply(200, {"entry": {}}),
        Reply(404, rpc_failure("not_found", "not_found")),
        Reply(404, b"nothing here"),
    )
    files = workspace_for(fake).files
    assert await files.exists("/a")
    assert not await files.exists("/a")
    with pytest.raises(NotFoundError):
        await files.exists("/a")


async def test_a_change_is_not_repeated(fake: Fake) -> None:
    fake.rpc(f"{FILESYSTEM}/Move", no_answer)
    with pytest.raises(APIConnectionError):
        await workspace_for(fake).files.move("/a", "/b")


async def test_watch(fake: Fake) -> None:
    lost = rpc_failure("unavailable", "unavailable", retryable=True)
    fake.rpc(
        f"{FILESYSTEM}/WatchDir",
        Stream(
            [
                {"started": {}},
                {"heartbeat": {}},
                {
                    "filesystem": {
                        "path": "/d/a",
                        "type": "FILESYSTEM_EVENT_TYPE_CREATE",
                        "entry": {"path": "/d/a", "name": "a", "type": "ENTRY_TYPE_FILE"},
                    }
                },
                {"filesystem": {"path": "/d/a", "type": "FILESYSTEM_EVENT_TYPE_REMOVE"}},
            ],
            end={"error": lost},
        ),
    )
    seen = []
    with pytest.raises(KibotosError, match="unavailable"):
        async for event in workspace_for(fake).files.watch("/d"):
            seen.append((event.type, event.path, event.entry and event.entry.type))
    assert seen == [("create", "/d/a", "file"), ("remove", "/d/a", None)]
    assert fake.received(f"{FILESYSTEM}/WatchDir")[0].message["includeEntry"] is True


@pytest.mark.parametrize("depth", [0, 65])
async def test_wrong_depths(fake: Fake, depth: int) -> None:
    with pytest.raises(ValueError, match="depth must be from 1 to 64"):
        await workspace_for(fake).files.list("/", depth=depth)


@pytest.mark.parametrize("mode", ["8", "0o999", "", 0o77777, "rwx"])
async def test_wrong_modes(fake: Fake, mode: str | int) -> None:
    with pytest.raises(ValueError, match="mode"):
        await workspace_for(fake).files.write("/a", b"", mode=mode)
