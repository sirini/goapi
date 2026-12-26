// 기본 이모티콘 "크레파스 로봇"을 다시 그린다. draw.html의 E에 표정을 더하면 그림이 하나 늘어난다.
// 이 폴더에서 `npm i --no-save sharp playwright && npx playwright install chromium` 후 `node make.mjs`를 실행한다.
import { mkdirSync, writeFileSync } from "node:fs"
import { fileURLToPath } from "node:url"
import { chromium } from "playwright"
import sharp from "sharp"

const FRAMES = 4
const out = fileURLToPath(new URL("../../internal/services/stickers/crayon-robot/", import.meta.url))
mkdirSync(out, { recursive: true })
const browser = await chromium.launch()
const page = await browser.newPage()
await page.goto(new URL("draw.html", import.meta.url).href)
for (const [index, name] of (await page.evaluate(() => window.names)).entries()) {
  const frames = []
  for (let frame = 0; frame < FRAMES; frame++) {
    const url = await page.evaluate(([n, f]) => window.render(n, f), [index, frame])
    frames.push(await sharp(Buffer.from(url.split(",")[1], "base64")).resize(200, 200).png().toBuffer())
  }
  const image = sharp(frames, { join: { animated: true } })
  const file = await image.webp({ quality: 74, alphaQuality: 80, effort: 6, loop: 0, delay: Array(FRAMES).fill(170) }).toBuffer()
  writeFileSync(`${out}${String(index + 1).padStart(2, "0")}-${name}.webp`, file)
}
await browser.close()
