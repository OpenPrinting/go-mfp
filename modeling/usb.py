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

# Interface functions, for InterfaceDescriptor.Function.
#
# Normally, the interface function is implied by its
# bInterfaceClass/bInterfaceSubClass/bInterfaceProtocol
# combination, and Function doesn't need to be specified.
#
# But some devices use non-standard combinations for the standard
# functions. For example, some HP printers implement IPP over USB
# at the vendor-specific 255/9/1 interfaces. Function allows to
# tell the simulator how such interfaces should be treated:
#
#   usb.InterfaceDescriptor(
#       bInterfaceClass = 255,
#       bInterfaceSubClass = 9,
#       bInterfaceProtocol = 1,
#       Function = usb.IPP_USB,
#       ...
#   )
class DEFAULT(keyword): pass        # Implied by Class/SubClass/Protocol
class OTHER(keyword): pass          # Not handled by the simulator
class PRINTER_UNIDIR(keyword): pass # Unidirectional printer, as 7/1/1
class PRINTER_BIDIR(keyword): pass  # Bidirectional printer, as 7/1/2
class IPP_USB(keyword): pass        # IPP over USB, as 7/1/4

# device is the model-settable variable that defines the
# USB device parameters.
device = None

