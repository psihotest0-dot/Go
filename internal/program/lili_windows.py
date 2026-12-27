"""Three things that work here, in the closed place, and break on the person's Windows (P194, 2026-12-27). Every Python the
checks start reads this first (sitecustomize), so a program that would not work there has red checks here too.

Only what a right program for both systems never meets is here. The keyboard is not: a program that reads keys on both takes
the way for Linux here, and it must work."""
import os
import time

os.environ["PYTHONTZPATH"] = ""  # Python on Windows has no time zones of its own: ZoneInfo("Europe/Sofia") is not found

strftime, rename = time.strftime, os.rename


def as_there(format, *when):
    marks = iter(format)
    for mark in marks:
        if mark == "%" and next(marks, "") == "-":
            raise ValueError("Invalid format string: %-d, %-m и другите с %- ги няма на Windows, където ще върви програмата; число без нула отпред е d.day, d.month, d.hour")
    return strftime(format, *when)


def without_replacing(src, dst, **folders):
    if not folders and os.path.lexists(src) and os.path.lexists(dst) and not os.path.samestat(os.lstat(src), os.lstat(dst)):
        raise FileExistsError(17, "на Windows, където ще върви програмата, rename не заменя файл, който вече го има; за замяна е os.replace", os.fspath(src), None, os.fspath(dst))
    return rename(src, dst, **folders)


time.strftime = as_there  # datetime.strftime and f"{d:%-d}" call it too
os.rename = without_replacing  # and Path.rename
