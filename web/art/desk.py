# The desk behind the panes of glass, one picture for each part of the app, all of one clay and one
# light, in black for the dark theme and in white for the light one:
#   trays   the rims of round trays in a stack, seen so close that only their curves are left
#           (the overview, and every page without a desk of its own)
#   units   long slabs one over another, as the units of a rack are (devices and racks)
#   lines   thick lines running side by side round a wide bend (cables and addresses)
#   sheets  large sheets of paper lying over each other, straight to the window (the plan)
# Rendered with Blender's Cycles and brought into a fixed range of tones, so that the words over
# it can be promised their contrast. It needs Blender as a Python module, which the app does not:
# run it in a container of its own from the folder web, and commit the two pictures.
#
#   docker run --rm -v "$PWD:/w" -w /w python:3.11-slim sh -c '
#     apt-get update -q && apt-get install -qy libxrender1 libxi6 libxkbcommon0 libsm6 libgl1 libxfixes3 libgomp1 &&
#     pip install -q bpy==4.2.0 "numpy<2" pillow --extra-index-url https://download.blender.org/pypi/ &&
#     for k in trays units lines sheets; do for t in dark light; do
#       python art/desk.py $k $t src/assets/$k-$t.webp; done; done'
#
# Two more arguments set the width and the samples, for a quick look.
import math
import sys
import tempfile

import bpy
import numpy as np
from PIL import Image

kind, theme, out = sys.argv[1], sys.argv[2], sys.argv[3]
width = int(sys.argv[4]) if len(sys.argv) > 4 else 2560
samples = int(sys.argv[5]) if len(sys.argv) > 5 else 48
dark = theme == "dark"

# The darkest and the lightest the picture may be, of 1. app.css names the same two for each
# theme (--desk-low, --desk-high), and test/ui/measure.mjs reads every word against both.
LOW, HIGH = (0.035, 0.2) if dark else (0.86, 0.985)

bpy.ops.wm.read_factory_settings(use_empty=True)
scene = bpy.context.scene

clay = bpy.data.materials.new("clay")
clay.use_nodes = True
face = clay.node_tree.nodes["Principled BSDF"].inputs
face["Base Color"].default_value = (0.03, 0.03, 0.03, 1) if dark else (0.78, 0.78, 0.78, 1)
face["Roughness"].default_value = 0.36 if dark else 0.5
face["Metallic"].default_value = 0.25 if dark else 0.0


def solid(v, f, rim):
    """One piece of clay with soft edges."""
    me = bpy.data.meshes.new("piece")
    me.from_pydata(v, [], f)
    me.materials.append(clay)
    o = bpy.data.objects.new("piece", me)
    edge = o.modifiers.new("edge", "BEVEL")
    edge.width, edge.segments = rim, 6
    scene.collection.objects.link(o)
    return o


def tray(x, y, r, foot, top):
    """A round tray: a wall from foot to top, closed over."""
    n, v = 720, []
    for i in range(n):
        a = 2 * math.pi * i / n
        v += [(x + r * math.cos(a), y + r * math.sin(a), z) for z in (foot, top)]
    f = [(2 * i, 2 * ((i + 1) % n), 2 * ((i + 1) % n) + 1, 2 * i + 1) for i in range(n)]
    solid(v, f + [tuple(2 * i + 1 for i in range(n))], 0.16)


def slab(x0, y0, x1, y1, foot, top, rim=0.14, turn=0.0):
    """A long block lying flat, turned by some degrees about the middle of the picture."""
    c, s = math.cos(math.radians(turn)), math.sin(math.radians(turn))
    v = [(x * c - y * s, x * s + y * c, z) for z in (foot, top) for x, y in ((x0, y0), (x1, y0), (x1, y1), (x0, y1))]
    solid(v, [(0, 3, 2, 1), (4, 5, 6, 7), (0, 1, 5, 4), (1, 2, 6, 5), (2, 3, 7, 6), (3, 0, 4, 7)], rim)


def line(points, r):
    """A thick round line through the points, smooth between them."""
    cu = bpy.data.curves.new("line", "CURVE")
    cu.dimensions, cu.bevel_depth, cu.bevel_resolution, cu.resolution_u = "3D", r, 16, 48
    sp = cu.splines.new("NURBS")
    sp.points.add(len(points) - 1)
    for p, at in zip(sp.points, points):
        p.co = (*at, 1)
    sp.use_endpoint_u, sp.order_u = True, 4
    cu.materials.append(clay)
    scene.collection.objects.link(bpy.data.objects.new("line", cu))


def lamp(place, turn, size, length, power, colour=(1, 1, 1)):
    la = bpy.data.lights.new("lamp", "AREA")
    la.shape, la.size, la.size_y, la.energy, la.color = "RECTANGLE", size, length, power, colour
    o = bpy.data.objects.new("lamp", la)
    o.location, o.rotation_euler = place, [math.radians(a) for a in turn]
    scene.collection.objects.link(o)


# What lies on the table. In each the upper left is left free: a page's title stands there, and no
# edge runs through it.
slab(-30, -30, 30, 30, -3, 0)
if kind == "trays":
    # Their middle is past the lower right corner.
    for i, r in enumerate((13, 9.8, 6.9, 4.2)):
        tray(8, -6.5, r, -2, (i + 1) * 0.6)
elif kind == "units":
    # Steps down to the right, each running out of the picture on both sides.
    for i, y in enumerate((0.9, -0.7, -2.3, -3.9, -5.5)):
        slab(-30, -30, 30, y, -2, (i + 1) * 0.5, turn=12)
elif kind == "lines":
    for i in range(5):
        d = i * 1.15
        line([(-11 + d * 0.2, -9 - d, 0.1), (-5 + d * 0.6, -5.5 - d, 0.1), (-1 + d, -1.5 - d, 0.1), (4 + d * 0.5, 1.8 - d * 1.05, 0.1), (12, 2.6 - d * 1.1, 0.1)], 0.46)
else:
    for x, y, z in ((-3.6, 3.1, 0.22), (0.4, 1.0, 0.44), (4.2, -1.4, 0.66)):
        slab(x, -30, 30, y, z - 0.2, z, rim=0.09)

# A long light from the upper left, and a weak cool one from the right.
lamp((-9, 9, 6.5), (0, -58, -45), 4, 12, 1000 if dark else 900)
lamp((11, 4, 5), (0, 62, 20), 3, 8, 160, (0.72, 0.88, 1.0))
world = bpy.data.worlds.new("world")
world.use_nodes = True
world.node_tree.nodes["Background"].inputs[0].default_value = (1, 1, 1, 1)
world.node_tree.nodes["Background"].inputs[1].default_value = 0.02 if dark else 0.55
scene.world = world

lens = bpy.data.cameras.new("camera")
lens.type, lens.ortho_scale = "ORTHO", 16
camera = bpy.data.objects.new("camera", lens)
camera.location = (0, 0, 20)
scene.collection.objects.link(camera)
scene.camera = camera

scene.render.engine = "CYCLES"
scene.cycles.device = "CPU"
scene.cycles.samples = samples
scene.cycles.use_denoising = True
scene.render.threads_mode = "FIXED"
scene.render.threads = 8
scene.render.resolution_x = width
scene.render.resolution_y = round(width * 10 / 16)
scene.view_settings.view_transform = "Standard"
scene.render.image_settings.file_format = "OPEN_EXR"
with tempfile.TemporaryDirectory() as folder:
    scene.render.filepath = folder + "/desk.exr"
    bpy.ops.render.render(write_still=True)
    shot = bpy.data.images.load(scene.render.filepath)
    w, h = shot.size
    a = np.array(shot.pixels[:], dtype=np.float64).reshape(h, w, 4)[::-1, :, :3]

# To the eye's scale, then into the range, whatever the lamps gave.
a = np.where(a <= 0.0031308, 12.92 * a, 1.055 * np.maximum(a, 0.0031308) ** (1 / 2.4) - 0.055)
low, high = np.percentile(a, [0.5, 99.7])
a = np.clip((a - low) / (high - low), 0, 1) * (HIGH - LOW) + LOW
# A grain of one step out of 256: without it the long slopes show as bands.
a = a * 255 + np.random.default_rng(1).uniform(-0.8, 0.8, a.shape[:2])[..., None]
a = np.clip(a.round(), math.floor(LOW * 255), math.ceil(HIGH * 255))
Image.fromarray(a.astype("uint8")).save(out, quality=94, method=6)
