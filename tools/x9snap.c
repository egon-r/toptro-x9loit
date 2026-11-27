// x9snap.c — screen/camera frame grabber for the TOPTRO X9 (armv7l, Linux 4.19).
//
// The stock kernel gives userland no way to grab pixels without ioctls:
//   - /dev/fb0 read() returns ENODEV (mmap-only driver);
//   - /dev/video0..1 (the auto-keystone camera) read() returns EINVAL
//     (mmap streaming only).
// Both need a native binary, hence this tool. Static, no arguments beyond:
//
//   x9snap fb  <out.raw>                 first 1920x1080 BGRA frame of /dev/fb0
//   x9snap cam <out.raw> [width height]  one frame from the keystone camera
//   x9snap info                           list camera formats and frame sizes
//
// Raw camera output keeps the driver's pixel format, which is printed on
// stderr as "FMT <fourcc> <w> <h> <bytesperline>"; convert on the host.
// The graphics layer (fb0) does not include hardware-decoded video planes.
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <sys/select.h>
#include <unistd.h>
#include <linux/fb.h>
#include <linux/videodev2.h>

static void die(const char *m) { fprintf(stderr, "%s: %s\n", m, strerror(errno)); exit(1); }

static int open_fb(void) {
  int fd = open("/dev/fb0", O_RDONLY);
  if (fd < 0) die("open /dev/fb0");
  return fd;
}

static void snap_fb(const char *out) {
  int fd = open_fb();
  struct fb_var_screeninfo v;
  if (ioctl(fd, FBIOGET_VSCREENINFO, &v)) die("FBIOGET_VSCREENINFO");
  if (v.bits_per_pixel != 32) { fprintf(stderr, "unsupported bpp %u\n", v.bits_per_pixel); exit(1); }
  size_t len = (size_t)v.yres_virtual * v.xres_virtual * 4;
  uint8_t *p = mmap(NULL, len, PROT_READ, MAP_SHARED, fd, 0);
  if (p == MAP_FAILED) die("mmap fb0");
  FILE *f = fopen(out, "w");
  if (!f) die("open out");
  size_t row = (size_t)v.xres * 4;
  for (uint32_t y = 0; y < v.yres; y++) fwrite(p + (size_t)y * v.xres_virtual * 4, 1, row, f);
  fclose(f);
  fprintf(stderr, "FMT BGRA %u %u %zu\n", v.xres, v.yres, row);
}

static void fourcc(char *d, uint32_t v) { d[0] = v & 0xff; d[1] = (v >> 8) & 0xff; d[2] = (v >> 16) & 0xff; d[3] = (v >> 24) & 0xff; d[4] = 0; }

static int open_cam(void) {
  int fd = open("/dev/video0", O_RDWR);
  if (fd < 0) die("open /dev/video0");
  return fd;
}

static void cam_info(void) {
  int fd = open_cam();
  struct v4l2_fmtdesc fm; char cc[5];
  for (fm.index = 0; ; fm.index++) {
    memset(&fm, 0, sizeof fm); fm.type = V4L2_BUF_TYPE_VIDEO_CAPTURE;
    if (ioctl(fd, VIDIOC_ENUM_FMT, &fm)) break;
    fourcc(cc, fm.pixelformat);
    printf("FMT %s %s\n", cc, fm.description);
    struct v4l2_frmsizeenum fs;
    for (fs.index = 0; ; fs.index++) {
      memset(&fs, 0, sizeof fs); fs.pixel_format = fm.pixelformat;
      if (ioctl(fd, VIDIOC_ENUM_FRAMESIZES, &fs)) break;
      if (fs.type == V4L2_FRMSIZE_TYPE_DISCRETE) printf("  %ux%u\n", fs.discrete.width, fs.discrete.height);
      else printf("  %u-%u x %u-%u (step %u/%u)\n", fs.stepwise.min_width, fs.stepwise.max_width, fs.stepwise.min_height, fs.stepwise.max_height, fs.stepwise.step_width, fs.stepwise.step_height);
    }
  }
  close(fd);
}

static void snap_cam(const char *out, int w, int h) {
  int fd = open_cam();
  struct v4l2_format fmt;
  memset(&fmt, 0, sizeof fmt); fmt.type = V4L2_BUF_TYPE_VIDEO_CAPTURE;
  if (ioctl(fd, VIDIOC_G_FMT, &fmt)) die("G_FMT");
  if (w > 0) { fmt.fmt.pix.width = w; fmt.fmt.pix.height = h; }
  if (ioctl(fd, VIDIOC_S_FMT, &fmt)) die("S_FMT");
  // S_FMT picks the closest supported size; ask again so the host knows what it got.
  if (ioctl(fd, VIDIOC_G_FMT, &fmt)) die("G_FMT");
  struct v4l2_requestbuffers req;
  memset(&req, 0, sizeof req); req.count = 1; req.type = V4L2_BUF_TYPE_VIDEO_CAPTURE; req.memory = V4L2_MEMORY_MMAP;
  if (ioctl(fd, VIDIOC_REQBUFS, &req)) die("REQBUFS");
  struct v4l2_buffer b;
  memset(&b, 0, sizeof b); b.type = req.type; b.memory = req.memory; b.index = 0;
  if (ioctl(fd, VIDIOC_QUERYBUF, &b)) die("QUERYBUF");
  void *p = mmap(NULL, b.length, PROT_READ | PROT_WRITE, MAP_SHARED, fd, b.m.offset);
  if (p == MAP_FAILED) die("mmap camera");
  if (ioctl(fd, VIDIOC_QBUF, &b)) die("QBUF");
  enum v4l2_buf_type t = V4L2_BUF_TYPE_VIDEO_CAPTURE;
  if (ioctl(fd, VIDIOC_STREAMON, &t)) die("STREAMON");
  fd_set rf; FD_ZERO(&rf); FD_SET(fd, &rf);
  struct timeval tv = { 3, 0 };
  int r = select(fd + 1, &rf, NULL, NULL, &tv);
  if (r <= 0) { fprintf(stderr, "no frame within 3s\n"); exit(2); }
  if (ioctl(fd, VIDIOC_DQBUF, &b)) die("DQBUF");
  FILE *f = fopen(out, "w");
  if (!f) die("open out");
  fwrite(p, 1, b.bytesused, f);
  fclose(f);
  ioctl(fd, VIDIOC_STREAMOFF, &t);
  char cc[5]; fourcc(cc, fmt.fmt.pix.pixelformat);
  fprintf(stderr, "FMT %s %u %u %u %u\n", cc, fmt.fmt.pix.width, fmt.fmt.pix.height, fmt.fmt.pix.bytesperline, b.bytesused);
  close(fd);
}

int main(int argc, char **argv) {
  if (argc >= 3 && !strcmp(argv[1], "fb")) { snap_fb(argv[2]); return 0; }
  if (argc >= 3 && !strcmp(argv[1], "cam")) { snap_cam(argv[2], argc >= 5 ? atoi(argv[3]) : 0, argc >= 5 ? atoi(argv[4]) : 0); return 0; }
  if (argc >= 2 && !strcmp(argv[1], "info")) { cam_info(); return 0; }
  fprintf(stderr, "usage: x9snap fb <out.raw> | x9snap cam <out.raw> [w h] | x9snap info\n");
  return 1;
}
