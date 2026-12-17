"""Write the FRU data of the pretend IPMI BMC: what a server's EEPROM says it is.

The layout is the one of the IPMI Platform Management FRU Information Storage Definition 1.0: an
8-byte common header, then a chassis, a board and a product area, each a multiple of 8 bytes
long and ending with a checksum byte that makes the area sum to zero. The values are made up.

Usage: python fru.py OUTPUT
"""

import sys

# Made-up values; the tests and the demo data compare against them.
CHASSIS_TYPE = 0x17  # rack mount chassis
CHASSIS_PART = "LS-CH1U"
CHASSIS_SERIAL = "LSC24000117"
BOARD_MANUFACTURER = "Lab Systems"
BOARD_PRODUCT = "LS-MB2"
BOARD_SERIAL = "LSB24000117"
BOARD_PART = "MB-2-01"
# Minutes since 1996-01-01 00:00 UTC; this is 2024-03-01 09:00 UTC.
BOARD_MFG_MINUTES = 14_813_820
PRODUCT_MANUFACTURER = "Lab Systems"
PRODUCT_NAME = "LS-1U-2"
PRODUCT_MODEL = "LS1U2-A"
PRODUCT_VERSION = "1.0"
PRODUCT_SERIAL = "LSX24000117"
PRODUCT_ASSET_TAG = "LAB-0117"


def field(text):
    """A field: a type/length byte (11b = 8-bit ASCII, then the length) and the text."""
    data = text.encode("ascii")
    assert len(data) < 64
    return bytes([0xC0 | len(data)]) + data


def checksum(data):
    """The byte that makes the sum of data and itself zero, modulo 256."""
    return (-sum(data)) & 0xFF


def area(body):
    """An area: format version, length in 8-byte units, body, end marker, padding, checksum."""
    data = bytearray([0x01, 0x00]) + body + bytes([0xC1])
    # Room for the checksum byte, rounded up to a multiple of 8.
    while (len(data) + 1) % 8:
        data.append(0x00)
    data[1] = (len(data) + 1) // 8
    data.append(checksum(data))
    return bytes(data)


def main(out):
    chassis = area(bytes([CHASSIS_TYPE]) + field(CHASSIS_PART) + field(CHASSIS_SERIAL))
    board = area(
        bytes([0x00])  # language: English
        + BOARD_MFG_MINUTES.to_bytes(3, "little")
        + field(BOARD_MANUFACTURER)
        + field(BOARD_PRODUCT)
        + field(BOARD_SERIAL)
        + field(BOARD_PART)
        + field("")  # FRU file id
    )
    product = area(
        bytes([0x00])  # language: English
        + field(PRODUCT_MANUFACTURER)
        + field(PRODUCT_NAME)
        + field(PRODUCT_MODEL)
        + field(PRODUCT_VERSION)
        + field(PRODUCT_SERIAL)
        + field(PRODUCT_ASSET_TAG)
        + field("")  # FRU file id
    )
    # Offsets are in 8-byte units from the start; the header itself takes the first unit.
    chassis_at = 1
    board_at = chassis_at + len(chassis) // 8
    product_at = board_at + len(board) // 8
    header = bytearray([0x01, 0x00, chassis_at, board_at, product_at, 0x00, 0x00])
    header.append(checksum(header))
    data = bytes(header) + chassis + board + product
    # ipmi_sim is given a fixed size; the rest of the EEPROM reads as empty.
    data += bytes(256 - len(data))
    with open(out, "wb") as f:
        f.write(data)


if __name__ == "__main__":
    main(sys.argv[1])
