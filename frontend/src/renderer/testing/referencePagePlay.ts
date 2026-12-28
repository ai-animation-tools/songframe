/** Согласование на обеих страницах показывает единственный подготовленный запрос до отправки. */
import { expect, within } from 'storybook/test';
import { sourcesTexts } from '@shared/texts/sources';
import { IMAGE_STORY_PROJECT } from './imageStories';
import { REFERENCE_PAGE_SHARED_DESCRIPTION, referencePageSnapshot, referencePageInspection } from './referencePageStories';

export async function expectReferenceConfirmation(confirmation: HTMLElement): Promise<string> {
  await expect(confirmation).toHaveTextContent('Оценка: 18 кредитов. Остаток: 120 кредитов. По таблице от 29.11.2026.');
  const prompt = within(confirmation).getByRole<HTMLTextAreaElement>('textbox', { name: sourcesTexts.confirmedPrompt }).value;
  await expect(referencePageInspection()).toMatchObject({
    creates: [{ project: IMAGE_STORY_PROJECT, prompt }],
    preparations: 1,
    generations: 0,
    attachments: []
  });
  return prompt;
}

/** После повтора меняется только общее описание. В описи без промпта допустимы и null, и отсутствие поля. */
export async function expectDescriptionSaved(before: ReturnType<typeof referencePageSnapshot>, page: 'sources' | 'cast'): Promise<void> {
  const saved = referencePageSnapshot();
  await expect(saved.sourceSaves).toBe(page === 'sources' ? 2 : 0);
  await expect(saved.castSaves).toBe(page === 'cast' ? 2 : 0);
  const [hero, garden] = before.manifest.references;
  const references = saved.manifest.references.map((ref) => ({
    ...ref,
    files: ref.files.map(({ prompt, ...file }) => (prompt == null ? file : { ...file, prompt }))
  }));
  await expect(references).toEqual([{ ...hero, description: REFERENCE_PAGE_SHARED_DESCRIPTION }, garden]);
  const [entity, world] = before.cast.entities;
  await expect(saved.cast.entities).toEqual([{ ...entity, appearance: REFERENCE_PAGE_SHARED_DESCRIPTION }, world]);
}
