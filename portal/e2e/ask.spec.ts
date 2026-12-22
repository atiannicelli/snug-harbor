import { expect, expectAccessible, isMobile, resetMock, test } from './fixtures';

test.beforeEach(async ({ page }, info) => {
  await resetMock(page);
  if (!info.tags.includes('@first-use')) {
    await page.addInitScript(() => localStorage.setItem('harbor.ask-notice', '1'));
  }
});

test('shows the medical notice once, then keeps a short one under the box', { tag: '@first-use' }, async ({ page }) => {
  await page.goto('/#/ask');
  const notice = page.getByRole('dialog', { name: 'Before you ask' });
  await expect(notice).toBeVisible();
  await expect(notice).toContainText('This is not medical advice.');
  await expect(notice).toContainText('doses and dosages');
  await expectAccessible(page);
  await notice.getByRole('button', { name: 'I understand' }).click();
  await expect(notice).toBeHidden();

  const note = page.locator('.composer-note');
  await expect(note).toBeVisible();
  await expect(note).toContainText('Not medical advice. Answers can be wrong, including doses and dosages.');
  await expect(note).toContainText('a professional');

  await page.reload();
  await expect(page.getByRole('heading', { level: 2, name: 'Ask or chat' })).toBeVisible();
  await expect(notice).toBeHidden();
});

test('streams an answer with thinking, tool calls and citations', async ({ page }) => {
  await page.goto('/#/ask');
  await expect(page.getByRole('heading', { level: 2, name: 'Ask or chat' })).toBeVisible();
  await expectAccessible(page);

  await page.getByLabel('Show reasoning').check();
  await page.getByRole('textbox', { name: 'Your question' }).fill('Someone is very cold and shivering. Is it hypothermia?');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  await expect(page).toHaveURL(/#\/ask\?session=ses_/);

  const answer = page.locator('article.message-assistant').last();
  await expect(answer).toHaveAttribute('aria-busy', 'false', { timeout: 20_000 });
  await expect(page.locator('.composer-note')).toContainText('Not medical advice.');
  await expect(answer.locator('details').first()).toContainText(/Thinking|Thought/);
  await answer.getByText(/Looked things up/).click();
  await expect(answer.getByText(/Searched everything/).first()).toBeVisible();
  const sources = answer.getByRole('list', { name: 'Sources' });
  await expect(sources).toBeVisible();
  const library = sources.getByRole('link').filter({ hasText: /Hypothermia/ }).first();
  await expect(library).toHaveAttribute('href', /#\/library\/read\?/);
  await expect(sources.locator('a[href*="#/maps"]').first()).toBeVisible();

  if (isMobile(page)) await page.getByRole('button', { name: 'Conversations', exact: true }).click();
  await expect(page.getByRole('complementary', { name: 'Conversations' }).getByRole('link').first()).toBeVisible();
  if (isMobile(page)) {
    await page.keyboard.press('Escape');
    await expect(page.getByRole('complementary', { name: 'Conversations' })).toBeHidden();
  }

  await library.click();
  await expect(page).toHaveURL(/#\/library\/read\?/);
});

test('re-attaches to an answer that is still being written after a reload', async ({ page }) => {
  await page.goto('/#/ask');
  await page.getByRole('textbox', { name: 'Your question' }).fill('Tell me slowly how to boil water safely');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  await expect(page).toHaveURL(/#\/ask\?session=ses_/);
  const answer = page.locator('article.message-assistant').last();
  await expect(answer).toHaveAttribute('aria-busy', 'true');
  await expect(answer.locator('.prose')).not.toBeEmpty({ timeout: 15_000 });

  await page.reload();
  const again = page.locator('article.message-assistant').last();
  await expect(again).toHaveAttribute('aria-busy', 'true');
  await expect(again).toHaveAttribute('aria-busy', 'false', { timeout: 30_000 });
  await expect(again.locator('.prose')).toContainText(/boil/i);
});

test('does not open a conversation that another browser started', async ({ page, browser, baseURL }) => {
  await page.goto('/#/ask?q=How%20do%20I%20boil%20water%3F');
  const box = page.getByRole('textbox', { name: 'Your question' });
  await expect(box).toHaveValue('How do I boil water?');
  await expect(page.locator('article.message-assistant')).toHaveCount(0);
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  await expect(page).toHaveURL(/#\/ask\?session=ses_/);
  const shared = page.url();

  const other = await browser.newContext({ baseURL });
  try {
    const stranger = await other.newPage();
    await stranger.goto(shared);
    await expect(stranger.getByRole('alert')).toContainText("This conversation isn't here");
    await expect(stranger.getByRole('alert')).toContainText('another browser');
  } finally {
    await other.close();
  }
});

test('stops an answer', async ({ page }) => {
  await page.goto('/#/ask');
  await page.getByRole('textbox', { name: 'Your question' }).fill('Explain slowly how to purify water');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  const answer = page.locator('article.message-assistant').last();
  await expect(answer).toHaveAttribute('aria-busy', 'true');
  await page.getByRole('button', { name: 'Stop' }).click();
  await expect(answer).toHaveAttribute('aria-busy', 'false');
  await expect(answer).toContainText(/Stopped/i);
});

test('chats without looking anything up, says so, and can check in the library', async ({ page }) => {
  await page.goto('/#/ask');
  await expect(page.getByLabel('Library')).toHaveValue('auto');

  await page.getByRole('textbox', { name: 'Your question' }).fill('hello');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  const answer = page.locator('article.message-assistant').last();
  await expect(answer).toHaveAttribute('aria-busy', 'false', { timeout: 20_000 });
  await expect(answer).toContainText('Hello!');
  await expect(answer.getByText(/Looked things up/)).toHaveCount(0);
  await expect(answer).toContainText('Answered from memory. Not looked up in the library.');

  await answer.getByRole('button', { name: 'Check in library' }).click();
  await expect(page.locator('article.message-assistant')).toHaveCount(2);
  const checked = page.locator('article.message-assistant').last();
  await expect(checked).toHaveAttribute('aria-busy', 'false', { timeout: 20_000 });
  await expect(checked).not.toContainText('Answered from memory');
});

test('turning the library off answers from memory and remembers the choice', async ({ page }) => {
  await page.goto('/#/ask');
  await page.getByLabel('Library').selectOption('off');
  await page.getByRole('textbox', { name: 'Your question' }).fill('How do I purify water without a filter?');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  const answer = page.locator('article.message-assistant').last();
  await expect(answer).toHaveAttribute('aria-busy', 'false', { timeout: 20_000 });
  await expect(answer.getByText(/Looked things up/)).toHaveCount(0);
  await expect(answer.getByRole('list', { name: 'Sources' })).toHaveCount(0);
  await expect(answer).toContainText('Not looked up in the library.');

  await page.reload();
  await expect(page.getByLabel('Library')).toHaveValue('off');
});

test('keeps the reasoning out of sight by default, and remembers when it is shown', async ({ page }) => {
  await page.goto('/#/ask');
  const toggle = page.getByLabel('Show reasoning');
  await expect(toggle).not.toBeChecked();

  await page.getByRole('textbox', { name: 'Your question' }).fill('Hi there');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  const answer = page.locator('article.message-assistant').last();
  await expect(answer).toHaveAttribute('aria-busy', 'false', { timeout: 20_000 });
  await expect(answer).toContainText('Hello!');
  await expect(answer.locator('details.thinking')).toHaveCount(0);

  await toggle.check();
  await page.reload();
  await expect(page.getByLabel('Show reasoning')).toBeChecked();
});

test('says it is working while the model reasons out of sight', async ({ page }) => {
  await page.goto('/#/ask');
  await page.getByRole('textbox', { name: 'Your question' }).fill('hello, answer slow');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  await expect(page.locator('article.message-assistant').last().getByText('Working on it…')).toBeVisible();
});

test('links lessons, files and collections, not only library pages', async ({ page }) => {
  await page.goto('/#/ask');
  await page.getByRole('textbox', { name: 'Your question' }).fill('Do you have a biology textbook or a fractions lesson?');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  const answer = page.locator('article.message-assistant').last();
  await expect(answer).toHaveAttribute('aria-busy', 'false', { timeout: 20_000 });
  const sources = answer.getByRole('list', { name: 'Sources' });
  await expect(sources.getByRole('link', { name: 'Intro to fractions' })).toHaveAttribute('href', /\/learn\/en\/learn\/#\/topics\/c\//);
  await expect(sources.getByRole('link', { name: 'Biology 2e' })).toHaveAttribute('href', /\/files\/stk_[A-Z0-9]+\/biology-2e\.pdf$/);
  await expect(sources.getByRole('link', { name: 'OpenStax textbooks' })).toHaveAttribute('href', /#\/files\?stores=/);
  await expect(sources.getByText('Khan Academy (English - US curriculum)')).toBeVisible();
});

test('explains when Ask is not stowed', async ({ page }) => {
  await resetMock(page, { askAvailable: false });
  await page.goto('/#/ask');
  await expect(page.getByText(/not stowed|isn't available|unavailable/i).first()).toBeVisible();
});
