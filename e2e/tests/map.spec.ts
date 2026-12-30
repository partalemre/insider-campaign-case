import { expect, test, type Page } from '@playwright/test'

// The two views of the same dots, in a real browser: what the plain functions
// of map.test.ts cannot see is the focus, the pointer and the width.

// Where Ankara stands in the box of the dots: the country fills its width, or
// what the lines below it leave of its height (fitting in map.ts).
function ankara({ width, height }: { width: number; height: number }) {
  const room = height - (width < 560 ? 48 : 34)
  const scale = Math.min((width - 12) / 14.88, (room - 12) / 6.28)
  return { x: width / 2 - 1.85 * scale, y: room / 2 - 0.97 * scale }
}

async function open(page: Page) {
  await page.goto('/')
  const dots = page.locator('[data-test="dots"]')
  await expect(dots).toHaveAttribute('data-dots', '5000')
  return {
    dots,
    tag: page.locator('[data-test="tag"]'),
    strip: page.locator('[data-test="person"]'),
    people: page.getByRole('button', { name: 'Kişiler' }),
    map: page.getByRole('button', { name: 'Harita' }),
    numbers: () => page.locator('[data-test="cities"] li').evaluateAll((all) => all.map((one) => Number((one as HTMLElement).dataset.n))),
    wide: () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth),
  }
}

test('the map is a second view of the same dots: the same person, by key and by pointer', async ({ page }) => {
  const { dots, tag, strip, people, map, numbers } = await open(page)
  await expect(people).toHaveAttribute('aria-pressed', 'true')
  const place = await dots.boundingBox()

  await dots.focus()
  await page.keyboard.press('End')
  const chosen = await strip.innerText()
  // With the mouse, and with the keyboard: the focus passes over the buttons.
  await map.click()
  await expect(dots).toHaveAttribute('data-view', 'harita')
  expect(await strip.innerText()).toBe(chosen)
  await dots.press('Shift+Tab')
  await expect(map).toBeFocused()
  await page.keyboard.press('Shift+Tab')
  await page.keyboard.press('Enter')
  await expect(dots).toHaveAttribute('data-view', 'kisiler')
  expect(await strip.innerText()).toBe(chosen)
  // The map took no room from the dots.
  expect(await dots.boundingBox()).toEqual(place)

  await map.click()
  expect((await numbers()).reduce((sum, n) => sum + n, 0)).toBe(5000)
  await dots.focus()
  // Every key goes on, from city to city, until nobody is left in the east.
  for (let i = 0; i < 150; i++) await page.keyboard.press('ArrowRight')
  const east = await strip.innerText()
  expect(east).toMatch(/Trabzon|Diyarbakır/)
  await page.keyboard.press('ArrowRight')
  expect(await strip.innerText()).toBe(east)
  await page.keyboard.press('ArrowLeft')
  expect(await strip.innerText()).not.toBe(east)
  await page.keyboard.press('Escape')
  await expect(tag).toHaveCount(0)
})

test('on the map the person seen under the lens is the one a click takes', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const { dots, tag, strip, map } = await open(page)
  await map.click()
  // Without motion the map is there two frames later, and stays as it is.
  const shot = async (wait: number) => {
    await page.waitForTimeout(wait)
    return (await dots.screenshot()).toString('base64')
  }
  await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))))
  expect((await shot(0)) === (await shot(400))).toBe(true)

  // The pointer goes to a dot the lens has opened and back: each time the
  // same person, so the lens stayed where it was.
  const box = (await dots.boundingBox())!
  const { x, y } = ankara(box)
  const over = async (by: number) => {
    await page.mouse.move(box.x + x + by, box.y + y)
    await expect(strip).toContainText('Ankara')
    return strip.innerText()
  }
  const first = await over(0)
  const second = await over(26)
  expect(second).not.toBe(first)
  expect(await over(0)).toBe(first)
  expect(await over(26)).toBe(second)
  await dots.click({ position: { x: x + 26, y } })
  await page.mouse.move(box.x - 40, box.y)
  expect(await strip.innerText()).toContain(second)
  await expect(tag).toBeVisible()
})

test.describe('on a phone', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true })
  test('the map is no wider than the screen, and a tap chooses somebody of the city', async ({ page }) => {
    const { dots, strip, map, numbers, wide } = await open(page)
    await map.tap()
    expect(await wide()).toBeLessThanOrEqual(0)
    expect((await numbers()).reduce((sum, n) => sum + n, 0)).toBe(5000)
    const { x, y } = ankara((await dots.boundingBox())!)
    await dots.tap({ position: { x, y } })
    await expect(strip).toContainText('Ankara')
    // A second tap, on a dot the lens shows beside the first: another person
    // of the same city, and the first is not taken again.
    const first = await strip.innerText()
    await dots.tap({ position: { x: x + 26, y } })
    await expect(strip).toContainText('Ankara')
    expect(await strip.innerText()).not.toBe(first)
    expect(await wide()).toBeLessThanOrEqual(0)
  })
})
