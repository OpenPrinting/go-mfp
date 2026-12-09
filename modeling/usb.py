# MFP - Miulti-Function Printers and scanners toolkit
# Printer and scanner modeling.
#
# Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
# See LICENSE for license terms and conditions
#
# USB-related definitions

from helpers import collection, keyword

# USB types
class DeviceDescriptor(collection): pass
class ConfigurationDescriptor(collection): pass
class Interface(collection): pass
class InterfaceDescriptor(collection): pass
class EndpointDescriptor(collection): pass

# Keywords
class IN(keyword): pass
class OUT(keyword): pass

# Class is the USB Class/SubClass/Protocol combination.
#
# It is used by InterfaceDescriptor.Function, when the device implements
# a standard function at the interface with non-standard class codes.
# For example, some HP printers implement IPP over USB (normally 7/1/4)
# at the vendor-specific 255/9/1 interfaces:
#
#   usb.InterfaceDescriptor(
#       bInterfaceClass = 255,      # This is what the USB host sees
#       bInterfaceSubClass = 9,
#       bInterfaceProtocol = 1,
#       Function = usb.Class(7, 1, 4), # This is how simulator treats it
#       ...
#   )
#
# Function is not sent to the USB host. A plain tuple, (7, 1, 4),
# is accepted as well.
class Class(tuple):
    def __new__(cls, Class: int, SubClass: int, Protocol: int):
        return super().__new__(cls, (Class, SubClass, Protocol))

    def __repr__(self):
        return "usb.Class(%d, %d, %d)" % self

# device is the model-settable variable that defines the
# USB device parameters.
device = None

