"""Direct low-brightness panel test; no Wi-Fi or credentials required.

python3 -m mpremote connect /dev/ttyACM1 run interstate/tests/board_panel.py
"""

import time
from interstate75 import Interstate75, DISPLAY_INTERSTATE75_64X32
from picographics import PicoGraphics, PEN_RGB888

board = Interstate75(display=DISPLAY_INTERSTATE75_64X32)


def bars(label):
    graphics = board.display
    graphics.set_pen(graphics.create_pen(0, 0, 0))
    graphics.clear()
    for x, width, rgb in ((0, 21, (40, 0, 0)), (21, 22, (0, 40, 0)), (43, 21, (0, 0, 40))):
        graphics.set_pen(graphics.create_pen(*rgb))
        graphics.rectangle(x, 0, width, 32)
    board.update()
    board.set_led(4, 4, 4)
    print(label, "red/green/blue bars for 25 seconds")
    time.sleep(25)


bars("Pimoroni default renderer:")
board.display = PicoGraphics(display=DISPLAY_INTERSTATE75_64X32, pen_type=PEN_RGB888)
bars("Explicit RGB888 renderer:")
print("Panel test finished; automatic startup remains disabled")
