# MFP - Miulti-Function Printers and scanners toolkit
# Printer and scanner modeling.
#
# Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
# See LICENSE for license terms and conditions
#
# Template for generated models

#-
# This is the generated MFP model file.
# You probably need to edit it appropriately before use.

#-ipp
# IPP printer attributes:
ipp.printer = $IPP

#-escl
# eSCL scanner parameters:
escl.scanner = $ESCL

# ----- PUT YOUR ESCL HOOKS HERE -----

# Hooks are called as hook(q, obj), where q is the query.Query
# and obj is the eSCL object, specific to the operation. Hooks
# modify obj in place and may reject the query by raising
# query.HTTPError(status, message).
#
#   Hook                                    obj
#   escl.hook.ScannerCapabilities.request   None
#   escl.hook.ScannerCapabilities.response  escl.ScannerCapabilities
#   escl.hook.ScannerStatus.request         None
#   escl.hook.ScannerStatus.response        escl.ScannerStatus
#   escl.hook.ScanJobs.request              escl.ScanSettings
#   escl.hook.ScanJobs.response             escl.ScanJobsResponse
#   escl.hook.NextDocument.request          escl.JobRef
#   escl.hook.NextDocument.response         escl.ImageFilter
#   escl.hook.DeleteJob.request             escl.JobRef
#
# Example:
#
#   def on_scan_jobs (q: query.Query, ss: escl.ScanSettings):
#       if ss.XResolution is not None and ss.XResolution > 600:
#           ss.XResolution = 600
#
#   escl.hook.ScanJobs.request = on_scan_jobs

#-wsd
# WS-Scan (WSD) scanner parameters:
wsd.scanner = $WSD

#-dnssd
# DNS-SD parameters
dnssd.device = $DNSSD

#-usb
# USB device descriptor
usb.device = $USB

