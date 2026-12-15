/** Общие проверки историй производства. */
import { componentsTexts } from '@shared/texts/components';
import { expect, spyOn } from 'storybook/test';

/** Даже отклонённая попытка отправки недопустима при просмотре, подготовке и получении результата. */
export const withoutSubmission = {
  beforeEach() {
    spyOn(window.api.production, 'submit');
  },
  async afterEach() {
    await expect(window.api.production.submit).not.toHaveBeenCalled();
  }
};

/** У миниатюры после номера идут роль и состояние, у области замечания может быть дата. */
export const frameButton = (id: string) => ({ name: (name: string) => name.startsWith(componentsTexts.gallery.openLarge({ label: id }) + ' ·') });
export const noteScope = (label: string) => (text: string) => text === label || text.startsWith(label + ' ·');
