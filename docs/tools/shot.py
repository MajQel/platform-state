from playwright.sync_api import sync_playwright
with sync_playwright() as p:
    b = p.chromium.launch(executable_path="/usr/bin/google-chrome")
    pg = b.new_page(device_scale_factor=2, viewport={"width": 1400, "height": 900})
    pg.goto("file:///tmp/shot/demo.html")
    pg.locator(".term").screenshot(path="/tmp/shot/screenshot.png")
    b.close()
