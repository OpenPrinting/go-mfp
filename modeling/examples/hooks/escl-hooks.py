# MFP - Miulti-Function Printers and scanners toolkit
# Printer and scanner modeling.
#
# Copyright (C) 2026 and up by GO-MFP authors.
# See LICENSE for license terms and conditions
#
# Examples of eSCL hooks
#
# This is not a complete model. These hooks are meant to be added to
# any model that defines escl.scanner (for example,
# OpenPrinting-eSCL-Scanner.py).
#
# Hooks are attached to the eSCL operations by name. Each operation
# has a .request hook, called when the request is received, and a
# .response hook, called when the response is ready to be sent:
#
#   Operation                  .request gets          .response gets
#   -------------------------  ---------------------  ------------------------
#   ScannerCapabilities        None                   escl.ScannerCapabilities
#   ScannerStatus              None                   escl.ScannerStatus
#   ScanJobs                   escl.ScanSettings      escl.ScanJobsResponse
#   NextDocument               escl.JobRef            escl.ImageFilter
#   DeleteJob                  escl.JobRef            -
#
# Every hook is called as hook(q, obj):
#   q    query.Query, the HTTP query: q.request and q.response
#        are the HTTP headers (http.client.HTTPMessage).
#   obj  the eSCL object from the table above.
#
# Hooks change obj in place, touching only the fields they care
# about. They don't need to return anything.
#
# To reject the request, a hook raises query.HTTPError with the
# HTTP status to return. Any other exception is treated as a bug in
# the model: it is logged with a traceback and the client gets
# 500 Internal Server Error.

from http import HTTPStatus

# ----------------------------------------------------------------------
# Example 1: modify the request
#
# The scanner accepts any resolution, but never scans above
# 600 DPI.
# ----------------------------------------------------------------------

def clamp_resolution(q: query.Query, ss: escl.ScanSettings):
    if ss.XResolution is not None and ss.XResolution > 600:
        ss.XResolution = 600
    if ss.YResolution is not None and ss.YResolution > 600:
        ss.YResolution = 600

# ----------------------------------------------------------------------
# Example 2: reject the request with the specific HTTP status
#
# The scanner returns 409 Conflict if ADF scanning is requested while
# the ADF is empty.
#
# Each operation has one hook. To do several things, call them
# from that hook.
# ----------------------------------------------------------------------

adf_loaded = False

def on_scan_jobs(q: query.Query, ss: escl.ScanSettings):
    if ss.InputSource == escl.Feeder and not adf_loaded:
        raise query.HTTPError(HTTPStatus.CONFLICT, "ADF is empty")

    clamp_resolution(q, ss)

escl.hook.ScanJobs.request = on_scan_jobs

# ----------------------------------------------------------------------
# Example 3: modify the response
#
# Keep ScannerStatus consistent with Example 2.
# ----------------------------------------------------------------------

def on_scanner_status(q: query.Query, status: escl.ScannerStatus):
    if adf_loaded:
        status.AdfState = escl.ScannerAdfLoaded
    else:
        status.AdfState = escl.ScannerAdfEmpty

escl.hook.ScannerStatus.response = on_scanner_status

# ----------------------------------------------------------------------
# Example 4: stateful hook
#
# Simulate an ADF jam on the 3rd page. Module-level variables
# are enough for simple cases. A callable object keeps the
# state together with the code.
# ----------------------------------------------------------------------

class JamOnPage:
    def __init__(self, page: int):
        self.page = page
        self.served = 0

    def __call__(self, q: query.Query, job: escl.JobRef):
        self.served += 1
        if self.served == self.page:
            raise query.HTTPError(HTTPStatus.SERVICE_UNAVAILABLE,
                                  "simulated ADF jam")

escl.hook.NextDocument.request = JamOnPage(3)

# ----------------------------------------------------------------------
# Example 5: change the returned image
#
# escl.ImageFilter has attributes, like the other eSCL types, and all
# of them are None by default (no conversion). This scanner always
# returns JPEG images, whatever format was requested.
# ----------------------------------------------------------------------

def on_next_document(q: query.Query, flt: escl.ImageFilter):
    flt.OutputFormat = "image/jpeg"

escl.hook.NextDocument.response = on_next_document

# ----------------------------------------------------------------------
# Example 6: HTTP headers
#
# q.request and q.response are the HTTP headers
# (http.client.HTTPMessage). Changes of q.response are sent
# to the client.
# ----------------------------------------------------------------------

def on_scanner_capabilities(q: query.Query, caps: escl.ScannerCapabilities):
    q.response["Server"] = "Example HTTP Server"

escl.hook.ScannerCapabilities.response = on_scanner_capabilities
