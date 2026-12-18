# MFP - Miulti-Function Printers and scanners toolkit
# Printer and scanner modeling.
#
# Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
# See LICENSE for license terms and conditions
#
# HTTP-level queries

from dataclasses import dataclass
from http.client import HTTPMessage

# Query represents the HTTP query being processed
@dataclass
class Query:
    request: HTTPMessage = None
    response: HTTPMessage = None

# HTTPError, raised by a hook, rejects the query with the specified
# HTTP status. For example:
#
#   raise query.HTTPError(HTTPStatus.CONFLICT, "ADF is empty")
#
# Headers, set by the hook in q.response, are preserved, so the hook
# can add, for example, Retry-After header to the 503 response.
class HTTPError(Exception):
    def __init__(self, status: int, message: str = None):
        status = int(status)
        if status < 400 or status > 599:
            raise ValueError(f"HTTPError: invalid status {status}")

        super().__init__(status, message)
        self.status = status
        self.message = message

    def __str__(self):
        if self.message:
            return f"{self.status} {self.message}"
        return str(self.status)

# call calls the hook. It is used by the Go side of the model.
#
# It returns None if hook has completed normally or HTTPError,
# if query was rejected by the hook. Other exceptions are
# propagated to the caller.
def call(hook, q: Query, obj):
    try:
        hook(q, obj)
    except HTTPError as e:
        return e

    return None

