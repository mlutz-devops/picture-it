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
