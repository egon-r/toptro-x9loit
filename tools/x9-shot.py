#!/usr/bin/env python3
# /// script
# requires-python = ">=3.9"
# dependencies = ["pillow"]
# ///
"""Grab one frame of the projected picture through the projector's keystone camera.

The camera faces the screen, so its JPEG is the projection mirrored
and small inside the frame. This pulls the frame (tools/x9snap must be on the
projector, see tools/build-x9snap.sh), flips it, optionally crops to the screen
and upscales it.

  x9-shot.py                             -> ./shot.jpg (full camera frame)
  x9-shot.py --crop 0.25,0,0.74,0.82     -> screen only, where those fractions
                                            are left,top,right,bottom of the frame

Hardware-decoded video may not reach the screen capture path the same way as
the graphics layer; what the camera sees is what the viewer sees, so unlike a
framebuffer dump this includes video.
"""
import argparse
import io
import subprocess
import sys

from PIL import Image

REMOTE = "/data/customer/x9snap"


def grab(ip: str, remote: str) -> bytes:
    ssh = ["ssh", "-p", "2222", "-o", "BatchMode=yes", "-o", "ConnectTimeout=8", f"root@{ip}"]
    # The filesystem is relabelled at boot and the binary then loses exec permission, so re-label each run.
    subprocess.run(ssh + [f"chcon user_u:object_r:bin_exec {remote} 2>/dev/null; {remote} cam /dev/shm/x9shot.jpg"], check=True, capture_output=True)
    return subprocess.run(ssh + ["cat /dev/shm/x9shot.jpg; rm -f /dev/shm/x9shot.jpg"], check=True, capture_output=True).stdout


def crop_box(size: tuple[int, int], frac: str) -> tuple[int, int, int, int]:
    l, t, r, b = (float(v) for v in frac.split(","))
    return round(l * size[0]), round(t * size[1]), round(r * size[0]), round(b * size[1])


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("-o", "--out", default="shot.jpg")
    ap.add_argument("--ip", default="192.168.0.70")
    ap.add_argument("--remote", default=REMOTE, help="path of x9snap on the projector")
    ap.add_argument("--crop", metavar="L,T,R,B", help="keep only this fraction of the frame (0-1 each)")
    ap.add_argument("--width", type=int, default=1600, help="output width in pixels, 0 to keep the camera's")
    a = ap.parse_args()

    img = Image.open(io.BytesIO(grab(a.ip, a.remote))).transpose(Image.FLIP_LEFT_RIGHT)
    if a.crop:
        img = img.crop(crop_box(img.size, a.crop))
    if a.width and img.width != a.width:
        img = img.resize((a.width, round(img.height * a.width / img.width)), Image.LANCZOS)
    img.save(a.out, quality=90)
    print(f"{a.out} {img.width}x{img.height}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
