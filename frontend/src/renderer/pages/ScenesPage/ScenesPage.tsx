import { scenesTexts } from '@shared/texts/scenes';
import { commonTexts } from '@shared/texts/common';
/**
 * Дашборд сцен: сводка, шкала, сетка карточек, подробности плана (постановка и состояние до и после) и отбор сцен
 * для ручного монтажа.
 * Видео, опоры и промпт принятого плана показывает «Производство», куда ведёт кнопка карточки.
 */

import { type ReactElement, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { usePageLoading } from '../../components/PageLoader';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { Alert, Box, Button, Checkbox, FormControlLabel, Stack, Typography } from '@mui/material';
import type { DashboardView } from '@shared/types';
import { useApp } from '../../state';
import { SceneCard, ScenesSummary, ScenesTimeline, ShotDetails } from './components';
import type { Filter } from './types';
import { PageActionBar } from '../../components/PageActionBar';
import { ActionButton } from '../../components/ActionButton';
import ReplayIcon from '@mui/icons-material/Replay';
import RefreshIcon from '@mui/icons-material/Refresh';
import MovieIcon from '@mui/icons-material/Movie';
import SelectAllIcon from '@mui/icons-material/SelectAll';
import DeselectIcon from '@mui/icons-material/Deselect';
import { LinkedText } from '../../components/LinkedText';
import { ListDetailLayout } from '../../components/ListDetailLayout';
import { defaultShot } from '../../components/shotState';
import { useStickyTop } from '../../hooks/useStickyTop';
import { RequestScope } from '../../hooks/requestScope';

export function ScenesPage(): ReactElement {
  const { state, notify, describeError } = useApp();
  const project = state?.current ?? '';
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  // Сохранённый снимок принадлежит проекту: после переключения прежние планы не выдаются за новые.
  const [reading, setReading] = useState<{ project: string; view: DashboardView | null; error: string | null }>({ project, view: null, error: null });
  const { view, error: loadError } = reading.project === project ? reading : { view: null, error: null };
  const readScope = useRef(new RequestScope()).current;
  readScope.update(project);
  const [filter, setFilter] = useState<Filter>('all');
  const [query, setQuery] = useState('');
  const [montageShots, setMontageShots] = useState<string[]>([]);
  // Закреплённая панель выбранного плана стоит под шапкой и панелью действий; панель появляется после загрузки сводки.
  const { barRef, stickyTop } = useStickyTop([view]);
  useEffect(() => setMontageShots([]), [project]);
  const selected = params.get('shot');

  const load = useCallback(async () => {
    // Как в чтении проверок: новый refresh и смена проекта отзывают владение поздним ответом.
    if (!readScope.capture(project)()) return;
    readScope.invalidate();
    const current = readScope.capture(project);
    setReading((previous) => ({ project, view: previous.project === project ? previous.view : null, error: null }));
    try {
      const next = await window.api.dashboard.view(project);
      if (current()) setReading({ project, view: next, error: null });
    } catch (error) {
      if (current()) setReading((previous) => ({ project, view: previous.project === project ? previous.view : null, error: describeError(error) }));
    }
  }, [project, describeError, readScope]);
  useEffect(() => {
    void load();
    return () => readScope.invalidate();
  }, [load, readScope]);

  const shots = useMemo(() => view?.shots ?? [], [view]);
  const visible = useMemo(() => {
    const needle = query.trim().toLowerCase();
    // Как в сводке dashboard: повреждённая или устаревшая попытка тоже требует продолжения работы.
    return shots.filter(
      (s) =>
        (filter === 'all' || s.state === filter || (filter === 'progress' && (s.state === 'unknown' || s.state === 'outdated'))) &&
        (!needle || [s.id, s.title, s.original, s.action, s.camera].join(' ').toLowerCase().includes(needle))
    );
  }, [shots, filter, query]);
  const shot = shots.find((s) => s.id === selected) ?? null;
  const select = (id: string): void => setParams({ shot: id }, { replace: true });
  // Как «Производство»: без ?shot= после загрузки открывается план по тому же правилу. Один раз на проект —
  // закрытая пользователем карточка не открывается снова при «Обновить».
  const autoSelected = useRef<string | null>(null);
  useEffect(() => {
    if (!view || autoSelected.current === project) return;
    autoSelected.current = project;
    const id = selected ? null : defaultShot(view.shots);
    if (id) setParams({ shot: id }, { replace: true });
  }, [view, project, selected, setParams]);
  const duration = view?.summary.duration ?? 0;

  // Пока данные страницы не готовы, общий прелоадер оболочки показывает индикатор.
  usePageLoading(!view && !loadError);
  // Отказ обновления не прячет последний успешный снимок, открытую карточку и выбор для монтажа.
  const readFailure = loadError ? (
    <Alert
      severity="error"
      action={
        !view ? (
          <Button startIcon={<ReplayIcon />} onClick={load}>
            {commonTexts.retry}
          </Button>
        ) : undefined
      }
    >
      <LinkedText text={loadError} />
    </Alert>
  ) : null;
  if (!view) return readFailure ?? <></>;
  const { summary } = view;

  return (
    <Stack spacing={2} sx={{ width: '100%', minWidth: 0 }}>
      <PageActionBar barRef={barRef}>
        <ScenesSummary summary={summary} />
        <Box sx={{ flex: 1 }} />
        <Button startIcon={<RefreshIcon />} onClick={load}>
          {commonTexts.refresh}
        </Button>
        {/* Выбор для пробы независим от открытой карточки: сцены попадут в монтаж в порядке песни. */}
        <ActionButton
          startIcon={<MovieIcon />}
          variant="contained"
          disabled={!montageShots.length}
          disabledReason={scenesTexts.selectForMontage}
          onClick={() =>
            navigate(
              `/project/montage?shots=${encodeURIComponent(
                shots
                  .filter((item) => montageShots.includes(item.id))
                  .map((item) => item.id)
                  .join(',')
              )}`
            )
          }
        >
          {scenesTexts.montageSelected({ count: montageShots.length })}
        </ActionButton>
      </PageActionBar>
      {readFailure}
      {view.problems.length ? (
        <Alert severity="warning">
          <ul style={{ margin: 0, paddingLeft: 18 }}>
            {view.problems.slice(0, 6).map((p) => (
              <li key={p}>
                <LinkedText text={p} />
              </li>
            ))}
          </ul>
        </Alert>
      ) : null}

      <ScenesTimeline
        shots={shots}
        selected={selected}
        filter={filter}
        query={query}
        duration={duration}
        visibleCount={visible.length}
        onSelect={select}
        onFilter={setFilter}
        onQuery={setQuery}
        actions={
          <>
            <ActionButton
              startIcon={<SelectAllIcon />}
              size="small"
              disabled={!visible.length}
              disabledReason={scenesTexts.noVisibleScenes}
              onClick={() => setMontageShots((current) => [...new Set([...current, ...visible.map((item) => item.id)])])}
            >
              {scenesTexts.markVisible}
            </ActionButton>
            <ActionButton
              startIcon={<DeselectIcon />}
              size="small"
              disabled={!montageShots.length}
              disabledReason={scenesTexts.noMarkedScenes}
              onClick={() => setMontageShots([])}
            >
              {scenesTexts.unmarkAll}
            </ActionButton>
          </>
        }
      />

      {/* Как на «Производстве»: список слева, выбранная сцена справа, ширина списка запоминается. */}
      <ListDetailLayout
        storageKey="songframe.scenes.list-width"
        defaultWidth={460}
        stickyTop={stickyTop}
        list={
          <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 220px), 1fr))', gap: 1.5, minWidth: 0 }}>
            {visible.map((s) => (
              <Box key={s.id}>
                <FormControlLabel
                  sx={{ ml: 0 }}
                  control={
                    <Checkbox
                      size="small"
                      checked={montageShots.includes(s.id)}
                      onChange={(event) => setMontageShots((current) => (event.target.checked ? [...current, s.id] : current.filter((id) => id !== s.id)))}
                    />
                  }
                  label={<Typography variant="caption">{scenesTexts.forMontage}</Typography>}
                />
                <SceneCard shot={s} selected={selected === s.id} onSelect={select} />
              </Box>
            ))}
            {!visible.length ? <Typography color="text.secondary">{scenesTexts.nothingFound}</Typography> : null}
          </Box>
        }
        detail={
          shot ? (
            <ShotDetails
              key={shot.id}
              shot={shot}
              onOpen={(path) => window.api.shell.openPath(path).catch((error) => notify(describeError(error), 'error'))}
              onNavigate={(to) => navigate(to)}
              onClose={() => setParams({}, { replace: true })}
            />
          ) : null
        }
      />
    </Stack>
  );
}
