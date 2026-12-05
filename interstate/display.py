"""Interstate output; preserve the last visible frame while reconnecting."""


class Display:
    def __init__(self, config):
        import interstate75
        from picographics import PicoGraphics, PEN_RGB888

        kind = getattr(
            interstate75,
            "DISPLAY_INTERSTATE75_%dX%d" % (config.DISPLAY_WIDTH, config.DISPLAY_HEIGHT),
        )
        cls = interstate75.Interstate75
        self.board = cls(
            display=kind,
            panel_type=getattr(cls, config.PANEL_TYPE),
            color_order=getattr(cls, config.COLOR_ORDER),
            stb_invert=config.STB_INVERT,
        )
        # RGB888 pens are packed colors, not entries in a growing indexed palette.
        self.board.display = PicoGraphics(display=kind, pen_type=PEN_RGB888)
        self.graphics = self.board.display
        self.width = config.DISPLAY_WIDTH
        self.height = config.DISPLAY_HEIGHT
        self.rotation = config.DISPLAY_ROTATION
        self.scale = tuple(int(i * config.DISPLAY_BRIGHTNESS) for i in range(256))
        self.graphics.set_pen(self.graphics.create_pen(0, 0, 0))
        self.graphics.clear()
        self.board.update()

    def status(self, state):
        colors = {"connecting": (8, 4, 0), "online": (0, 8, 0), "error": (8, 0, 0)}
        self.board.set_led(*colors[state])

    def render(self, grid):
        # Caller validates the entire frame before any pixels are drawn.
        for y, row in enumerate(grid):
            for x, pixel in enumerate(row):
                r, g, b = pixel
                self.graphics.set_pen(self.graphics.create_pen(
                    self.scale[r], self.scale[g], self.scale[b],
                ))
                if self.rotation == 180:
                    self.graphics.pixel(self.width - 1 - x, self.height - 1 - y)
                else:
                    self.graphics.pixel(x, y)
        self.board.update()

    def render_packet(self, data, initial):
        count = self.width * self.height
        if not data:
            raise ValueError("Empty panel update")
        if data[0] == 0 and len(data) == 1 + 3 * count:
            stride = 3
        elif (data[0] == 1 and not initial and 1 < len(data) < 1 + 3 * count
              and (len(data) - 1) % 5 == 0):
            stride = 5
            # Validate the whole patch before touching the framebuffer.
            last = -1
            for i in range(1, len(data), stride):
                index = (data[i] << 8) | data[i + 1]
                if not last < index < count:
                    raise ValueError("Invalid panel pixel index")
                last = index
        else:
            raise ValueError("Invalid panel update")

        index = 0
        for i in range(1, len(data), stride):
            if stride == 5:
                index = (data[i] << 8) | data[i + 1]
                i += 2
            x, y = index % self.width, index // self.width
            self.graphics.set_pen(self.graphics.create_pen(
                self.scale[data[i]], self.scale[data[i + 1]], self.scale[data[i + 2]],
            ))
            if self.rotation == 180:
                self.graphics.pixel(self.width - 1 - x, self.height - 1 - y)
            else:
                self.graphics.pixel(x, y)
            index += 1
        self.board.update()
