import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { MantineProvider, Modal, PasswordInput, Select, TextInput, Textarea, createTheme } from '@mantine/core';
import { api, apiData, transcriptionAudioURL, uploadTranscription } from './api';
import type { components } from './api-schema';
import { Icon, StatusIcon, statusLabel } from './icons';
import { ChatView, type Chat } from './chat';
import { CommandPalette, type Command } from './palette';
import { Player, toggleAudio } from './player';
import { Transcript } from './transcript';
import '@mantine/core/styles.css';
import '../web/styles.css';

type Config = components['schemas']['Config'];
type Job = components['schemas']['Job'];
type ChatGPTStatus = components['schemas']['ChatGPTStatus'];

const DEFAULT_MODEL = 'gpt-4o-transcribe-diarize';
const ASSEMBLY_MODEL = 'assemblyai-universal-2';
const ASSEMBLY_PRO_MODEL = 'assemblyai-universal-3-5-pro';
const ASSEMBLY_DIARIZED_MODEL = 'assemblyai-universal-2-diarize';
const ASSEMBLY_PRO_DIARIZED_MODEL = 'assemblyai-universal-3-5-pro-diarize';
const MODEL_COST_PER_MINUTE = { 'gpt-4o-transcribe': 0.006, [DEFAULT_MODEL]: null };
const ASSEMBLYAI_MODEL_COST_PER_HOUR = { [ASSEMBLY_MODEL]: 0.15, [ASSEMBLY_PRO_MODEL]: 0.21, [ASSEMBLY_DIARIZED_MODEL]: 0.17, [ASSEMBLY_PRO_DIARIZED_MODEL]: 0.23 };
const ASSEMBLYAI_PRICING_URL = 'https://www.assemblyai.com/pricing/';
const ASSEMBLYAI_MODELS = [
  [ASSEMBLY_PRO_MODEL, 'Universal-3.5 Pro · $0.21/hr'],
  [ASSEMBLY_PRO_DIARIZED_MODEL, 'Universal-3.5 Pro + speaker labels · $0.23/hr'],
  [ASSEMBLY_MODEL, 'Universal-2 · $0.15/hr'],
  [ASSEMBLY_DIARIZED_MODEL, 'Universal-2 + speaker labels · $0.17/hr'],
];
const MODELS = [
  [DEFAULT_MODEL, 'GPT-4o · Speaker diarization'],
  ['gpt-4o-transcribe', 'GPT-4o · Highest accuracy, no labels'],
];
const LANGUAGES = [
  ['auto', 'Auto-detect'], ['en', 'English'], ['fr', 'French'], ['es', 'Spanish'], ['de', 'German'],
  ['it', 'Italian'], ['pt', 'Portuguese'], ['ja', 'Japanese'], ['zh', 'Chinese'], ['ko', 'Korean'],
  ['ar', 'Arabic'], ['hi', 'Hindi'], ['ru', 'Russian'], ['nl', 'Dutch'], ['sv', 'Swedish'],
];
const theme = createTheme({
  primaryColor: 'accent',
  primaryShade: { light: 6, dark: 4 },
  colors: { accent: ['#f1f5e4', '#e2ebc9', '#d0deab', '#bdd08a', '#a3c15a', '#7f9f3e', '#5d7a2e', '#4e6727', '#405420', '#33431a'] },
  fontFamily: 'var(--font)',
  headings: { fontFamily: 'var(--font)' },
  defaultRadius: 'md',
});

const isMacDesktop = /Mac.*Electron/.test(navigator.userAgent);
const isMac = /Mac/.test(navigator.userAgent);
const MOD = isMac ? '⌘' : 'Ctrl ';

function prettySize(bytes = 0) {
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`;
  if (bytes < 1024 ** 3) return `${(bytes / 1024 ** 2).toFixed(1)} MB`;
  return `${(bytes / 1024 ** 3).toFixed(2)} GB`;
}

function baseName(filename = '') {
  return filename.replace(/\.[^.]+$/, '') || filename;
}

function formatDuration(seconds) {
  const totalMinutes = Math.max(1, Math.ceil(seconds / 60));
  const hours = Math.floor(totalMinutes / 60);
  const minutes = totalMinutes % 60;
  return hours ? `${hours} hr${hours === 1 ? '' : 's'}${minutes ? ` ${minutes} min` : ''}` : `${totalMinutes} min`;
}

function dateLabel(timestamp) {
  if (!timestamp) return '—';
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(timestamp * 1000));
}

function dayGroup(timestamp) {
  const today = new Date().setHours(0, 0, 0, 0);
  const day = new Date((timestamp || 0) * 1000).setHours(0, 0, 0, 0);
  const age = Math.round((today - day) / 86400000);
  if (age <= 0) return 'Today';
  if (age === 1) return 'Yesterday';
  return age < 7 ? 'Previous 7 days' : 'Older';
}

function jobErrorCopy(job) {
  const message = job?.message || statusLabel(job?.status);
  if (message.includes('Could not read this media file.')) {
    return {
      title: 'We couldn’t open this media file.',
      detail: 'Try a different audio or video file. If you run this Pangolin install, check that FFmpeg and FFprobe are installed.',
    };
  }
  return { title: message, detail: '' };
}

function modelLabel(model) {
  if (model === ASSEMBLY_PRO_DIARIZED_MODEL) return 'AssemblyAI · Universal-3.5 Pro with speaker labels';
  if (model === ASSEMBLY_DIARIZED_MODEL) return 'AssemblyAI · Universal-2 with speaker labels';
  if (model === ASSEMBLY_PRO_MODEL) return 'AssemblyAI · Universal-3.5 Pro';
  if (model === ASSEMBLY_MODEL) return 'AssemblyAI · Universal-2';
  return Object.fromEntries(MODELS)[model] || model || 'Unknown model';
}

function modelForProvider(provider, model) {
  if (provider === 'assemblyai') return ASSEMBLYAI_MODELS.some(([modelId]) => modelId === model) ? model : ASSEMBLY_MODEL;
  return ASSEMBLYAI_MODELS.some(([modelId]) => modelId === model) || !MODELS.some(([modelId]) => modelId === model) ? DEFAULT_MODEL : model;
}

function assemblyModelDescription(model) {
  if (model === ASSEMBLY_PRO_DIARIZED_MODEL) return 'Highest accuracy · speaker labels · $0.23 per audio hour.';
  if (model === ASSEMBLY_DIARIZED_MODEL) return 'Broad language coverage · speaker labels · $0.17 per audio hour.';
  if (model === ASSEMBLY_PRO_MODEL) return 'Highest accuracy · 18 languages · $0.21 per audio hour.';
  return 'Broad language coverage · 99+ languages · $0.15 per audio hour.';
}

function languageLabel(language) {
  return Object.fromEntries(LANGUAGES)[language || 'auto'] || language || 'Auto-detect';
}

function keyValidationError(message, status = 'unavailable') {
  return Object.assign(new Error(message), { keyValidation: true, keyStatus: status });
}

function Brand() {
  return <a className="brand" href="/" aria-label="Pangolin home"><img className="brand-mark" src="/logo.svg" alt="" /><span>Pangolin</span></a>;
}

function App() {
  const [jobs, setJobs] = useState<Job[]>([]);
  const [selectedJobId, setSelectedJobId] = useState(null);
  const [view, setView] = useState('new');
  const [section, setSection] = useState<'transcriptions' | 'studying'>('transcriptions');
  const [chats, setChats] = useState<Chat[]>([]);
  const [activeChatId, setActiveChatId] = useState<string | null>(null);
  const [chatgpt, setChatgpt] = useState<ChatGPTStatus | null>(null);
  const [chatgptWaiting, setChatgptWaiting] = useState(false);
  const [chatgptBusy, setChatgptBusy] = useState(false);
  const [chatgptError, setChatgptError] = useState('');
  const [file, setFile] = useState(null);
  const [fileName, setFileName] = useState('');
  const [audioDuration, setAudioDuration] = useState(null);
  const [settings, setSettings] = useState<Config>({ provider: 'openai', api_key: '', assemblyai_api_key: '', model: DEFAULT_MODEL, language: '', prompt: '' });
  const [settingsReady, setSettingsReady] = useState(false);
  const [settingsTouched, setSettingsTouched] = useState(false);
  const [configStatus, setConfigStatus] = useState('Loading saved settings…');
  const [keyCheck, setKeyCheck] = useState({ status: 'unchecked', message: '' });
  const [validatingKey, setValidatingKey] = useState(false);
  const [showKey, setShowKey] = useState(false);
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [uploadProgress, setUploadProgress] = useState<number | null>(null);
  const [retryingJobId, setRetryingJobId] = useState(null);
  const [deletingJobId, setDeletingJobId] = useState(null);
  const [error, setError] = useState('');
  const [globalError, setGlobalError] = useState('');
  const [copyLabel, setCopyLabel] = useState('Copy text');
  const [durationUnavailable, setDurationUnavailable] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [pendingDelete, setPendingDelete] = useState<Job | null>(null);
  const audioRef = useRef<HTMLAudioElement>(null);
  const lastJobId = useRef(null);
  const settingsTimer = useRef(null);
  const fileInput = useRef(null);

  const selectedJob = jobs.find((job) => job.id === selectedJobId) || null;
  const orderedJobs = useMemo(() => [...jobs].sort((a, b) => (b.created || 0) - (a.created || 0)), [jobs]);
  const isDiarize = settings.model === DEFAULT_MODEL;
  const activeAPIKey = settings.provider === 'assemblyai' ? settings.assemblyai_api_key : settings.api_key;
  const availableModels = settings.provider === 'assemblyai' ? ASSEMBLYAI_MODELS : MODELS;
  const readyToSubmit = settingsReady && Boolean(file) && Boolean(activeAPIKey.trim()) && !uploading && !validatingKey && !retryingJobId;

  const updateJob = useCallback((incoming) => {
    setJobs((current) => {
      const index = current.findIndex((job) => job.id === incoming.id);
      if (index < 0) return [incoming, ...current];
      const next = current.slice();
      next[index] = { ...next[index], ...incoming };
      return next;
    });
  }, []);

  const fetchJob = useCallback(async (id, detail = false) => {
    const incoming = await apiData(api.GET('/api/v1/transcriptions/{id}', {
      params: { path: { id }, query: detail ? { detail: '1' } : undefined },
      cache: 'no-store',
    }), 'Could not read transcription.');
    const enriched = { ...incoming, id };
    updateJob(enriched);
    return enriched;
  }, [updateJob]);

  const selectJob = useCallback(async (id) => {
    setSelectedJobId(id);
    setView('job');
    setError('');
    setGlobalError('');
    try {
      await fetchJob(id, true);
    } catch (cause) {
      setGlobalError(cause.message);
    }
  }, [fetchJob]);

  // Load the ChatGPT sign-in status in Studying, and poll while a browser sign-in is open.
  useEffect(() => {
    if (section !== 'studying') return;
    let cancelled = false;
    const load = () => apiData(api.GET('/api/v1/auth/chatgpt', { cache: 'no-store' }), 'Could not check the ChatGPT sign-in.')
      .then((status) => {
        if (cancelled) return;
        setChatgpt(status);
        if (status.connected || !status.pending) setChatgptWaiting(false);
      })
      .catch((cause) => { if (!cancelled) setChatgptError(cause.message); });
    load();
    if (!chatgptWaiting) return () => { cancelled = true; };
    const timer = window.setInterval(load, 2000);
    return () => { cancelled = true; window.clearInterval(timer); };
  }, [section, chatgptWaiting]);

  useEffect(() => {
    if (section !== 'studying') return;
    let cancelled = false;
    apiData(api.GET('/api/v1/chats', { cache: 'no-store' }), 'Could not load chats.')
      .then((data) => { if (!cancelled) setChats(data.chats); })
      .catch((cause) => { if (!cancelled) setChatgptError(cause.message); });
    return () => { cancelled = true; };
  }, [section]);

  function upsertChat(chat: Chat, select: boolean) {
    setChats((current) => [chat, ...current.filter((item) => item.id !== chat.id)]);
    if (select) setActiveChatId(chat.id);
  }

  function removeChat(id: string) {
    setChats((current) => current.filter((item) => item.id !== id));
    setActiveChatId(null);
  }

  async function signInChatGPT() {
    setChatgptBusy(true);
    setChatgptError('');
    try {
      const { url } = await apiData(api.POST('/api/v1/auth/chatgpt/login'), 'Could not start the ChatGPT sign-in.');
      window.open(url, '_blank');
      setChatgptWaiting(true);
    } catch (cause) {
      setChatgptError(cause instanceof Error ? cause.message : 'Could not start the ChatGPT sign-in.');
    } finally {
      setChatgptBusy(false);
    }
  }

  async function signOutChatGPT() {
    setChatgptBusy(true);
    setChatgptError('');
    try {
      setChatgpt(await apiData(api.DELETE('/api/v1/auth/chatgpt'), 'Could not sign out of ChatGPT.'));
      setChatgptWaiting(false);
    } catch (cause) {
      setChatgptError(cause instanceof Error ? cause.message : 'Could not sign out of ChatGPT.');
    } finally {
      setChatgptBusy(false);
    }
  }

  useEffect(() => {
    let cancelled = false;
    apiData(api.GET('/api/config', { cache: 'no-store' }), 'Could not load saved settings.')
      .then((config) => {
        if (cancelled) return;
        const provider = config.provider || 'openai';
        setSettings({ provider, api_key: config.api_key || '', assemblyai_api_key: config.assemblyai_api_key || '', model: modelForProvider(provider, config.model || DEFAULT_MODEL), language: config.language || '', prompt: config.prompt || '' });
        setSettingsReady(true);
        setConfigStatus('Saved locally');
      })
      .catch((cause) => { if (!cancelled) setGlobalError(cause.message); });
    apiData(api.GET('/api/v1/transcriptions', { cache: 'no-store' }), 'Could not load transcription history.')
      .then((data) => {
        if (cancelled) return;
        const initialJobs = data.jobs || [];
        setJobs(initialJobs);
        if (initialJobs.length) {
          setSelectedJobId(initialJobs[0].id);
          setView('job');
          fetchJob(initialJobs[0].id, true).catch((cause) => { if (!cancelled) setGlobalError(cause.message); });
        }
      })
      .catch((cause) => { if (!cancelled) setGlobalError(cause.message); });
    return () => { cancelled = true; };
  }, [fetchJob]);

  useEffect(() => {
    if (!settingsReady || !settingsTouched) return undefined;
    setConfigStatus('Unsaved changes');
    clearTimeout(settingsTimer.current);
    settingsTimer.current = setTimeout(async () => {
      setConfigStatus('Saving…');
      try {
        await apiData(api.POST('/api/config', { body: settings }), 'Could not save settings.');
        setConfigStatus('Saved locally');
      } catch (cause) {
        setConfigStatus('Settings could not be saved');
        setError(cause.message);
      }
    }, 500);
    return () => clearTimeout(settingsTimer.current);
  }, [settings, settingsReady, settingsTouched]);

  useEffect(() => {
    if (!file) {
      setAudioDuration(null);
      setDurationUnavailable(false);
      return undefined;
    }
    let active = true;
    const video = document.createElement('video');
    const objectURL = URL.createObjectURL(file);
    video.preload = 'metadata';
    video.muted = true;
    const timeout = setTimeout(() => {
      if (active) setDurationUnavailable(true);
    }, 12000);
    video.onloadedmetadata = () => {
      clearTimeout(timeout);
      if (active && Number.isFinite(video.duration)) {
        setAudioDuration(video.duration);
        setDurationUnavailable(false);
      }
    };
    video.onerror = () => {
      clearTimeout(timeout);
      if (active) setDurationUnavailable(true);
    };
    video.src = objectURL;
    return () => {
      active = false;
      clearTimeout(timeout);
      video.removeAttribute('src');
      video.load();
      URL.revokeObjectURL(objectURL);
    };
  }, [file]);

  const activeJobIds = jobs.filter((job) => ['processing', 'queued'].includes(job.status)).map((job) => job.id).join(',');
  useEffect(() => {
    if (!activeJobIds) return undefined;
    let alive = true;
    const timers = activeJobIds.split(',').map((id) => setInterval(async () => {
      try {
        const current = await fetchJob(id, false);
        if (alive && current.status === 'complete' && selectedJobId === id) await fetchJob(id, true);
      } catch (cause) {
        if (!alive) return;
        setJobs((current) => current.map((job) => job.id === id ? { ...job, status: 'error', message: cause.message } : job));
      }
    }, 1400));
    return () => { alive = false; timers.forEach(clearInterval); };
  }, [activeJobIds, fetchJob, selectedJobId]);

  const chooseFile = (next) => {
    if (!next) return;
    setFile(next);
    setFileName(baseName(next.name));
    setError('');
  };

  const openNewTranscription = () => {
    setSelectedJobId(null);
    setView('new');
    setGlobalError('');
    setError('');
    if (window.matchMedia('(max-width: 620px)').matches) {
      document.querySelector('#new-view')?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    }
  };

  const chooseAnotherFile = () => {
    openNewTranscription();
    window.requestAnimationFrame(() => fileInput.current?.click());
  };

  const openSettings = () => {
    setView('settings');
    setGlobalError('');
    setError('');
    if (window.matchMedia('(max-width: 620px)').matches) {
      document.querySelector('#settings-view')?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    }
  };

  const updateSetting = (key, value) => {
    setSettingsTouched(true);
    setSettings((current) => {
      if (key === 'provider') return { ...current, provider: value, model: modelForProvider(value, current.model) };
      return { ...current, [key]: value };
    });
    if (key === 'api_key' || key === 'assemblyai_api_key' || key === 'provider') setKeyCheck({ status: 'unchecked', message: '' });
  };

  const saveCurrentSettings = async () => {
    clearTimeout(settingsTimer.current);
    setConfigStatus('Saving…');
    await apiData(api.POST('/api/config', { body: settings }), 'Could not save settings.');
    setConfigStatus('Saved locally');
    setSettingsTouched(false);
  };

  const validateSavedAPIKey = async () => {
    if (!activeAPIKey.trim()) {
      const cause = keyValidationError('Add an API key in Settings before validating it.', 'invalid');
      setKeyCheck({ status: cause.keyStatus, message: cause.message });
      throw cause;
    }
    setValidatingKey(true);
    const providerName = settings.provider === 'assemblyai' ? 'AssemblyAI' : 'OpenAI';
    setKeyCheck({ status: 'checking', message: `Checking the saved key with ${providerName}…` });
    try {
      let result: components['schemas']['ValidationResult'];
      try {
        result = await apiData(api.POST('/api/config/validate', { cache: 'no-store' }), 'Could not verify the saved API key.');
      } catch (cause) {
        const status = cause instanceof Error && cause.message.includes('rejected') ? 'invalid' : 'unavailable';
        throw keyValidationError(cause instanceof Error ? cause.message : 'Could not verify the saved API key.', status);
      }
      if (result.valid !== true) throw keyValidationError(`${providerName} returned an unexpected validation response.`);
      setKeyCheck({ status: 'valid', message: `${providerName} accepted this API key.` });
      return true;
    } catch (cause) {
      const failure = cause.keyValidation ? cause : keyValidationError(`Could not reach ${providerName} to verify the key. Check your connection and try again.`);
      setKeyCheck({ status: failure.keyStatus, message: failure.message });
      throw failure;
    } finally {
      setValidatingKey(false);
    }
  };

  const checkAPIKey = async () => {
    setError('');
    if (!activeAPIKey.trim()) {
      const cause = keyValidationError('Add an API key before checking it.', 'invalid');
      setKeyCheck({ status: cause.keyStatus, message: cause.message });
      return;
    }
    try {
      await saveCurrentSettings();
      await validateSavedAPIKey();
    } catch (cause) {
      if (!cause.keyValidation) setError(cause.message || 'Could not save settings.');
    }
  };

  const startTranscription = async ({ audioFile, transcriptionName, model, language, prompt }) => {
    setUploadProgress(0);
    const created = await uploadTranscription(audioFile, {
        'X-Filename': encodeURIComponent(audioFile.name),
        'X-Name': encodeURIComponent(transcriptionName),
        'X-Model': model,
        'X-Language': language,
        'X-Prompt': encodeURIComponent(prompt),
      }, setUploadProgress);
    const job = {
      id: created.id, name: created.name, status: 'processing', progress: 1, message: 'Upload received…',
      transcript: '', filename: audioFile.name, file_size: audioFile.size, model, language, created: Date.now() / 1000,
    };
    updateJob(job);
    setSelectedJobId(job.id);
    setView('job');
    setGlobalError('');
    return job;
  };

  const submitTranscription = async (event) => {
    event.preventDefault();
    if (!file || !activeAPIKey.trim() || uploading || validatingKey || retryingJobId) return;
    const currentFile = file;
    const currentSettings = settings;
    const transcriptionName = fileName.trim() || baseName(currentFile.name) || currentFile.name;
    setUploading(true);
    setUploadProgress(null);
    setError('');
    try {
      await saveCurrentSettings();
      await validateSavedAPIKey();
      await startTranscription({
        audioFile: currentFile,
        transcriptionName,
        model: currentSettings.model,
        language: currentSettings.language,
        prompt: currentSettings.prompt,
      });
      setFile(null);
      setFileName('');
      if (fileInput.current) fileInput.current.value = '';
    } catch (cause) {
      if (cause.keyValidation) {
        setView('settings');
        setGlobalError('');
      } else {
        setError(cause.message);
      }
    } finally {
      setUploading(false);
      setUploadProgress(null);
    }
  };

  const retryTranscription = async (job) => {
    if (!job?.audio_available || retryingJobId || validatingKey || uploading) return;
    setRetryingJobId(job.id);
    setGlobalError('');
    try {
      await saveCurrentSettings();
      await validateSavedAPIKey();
      const blob = await apiData(api.GET('/api/v1/transcriptions/{id}/audio', {
        params: { path: { id: job.id } }, parseAs: 'blob', cache: 'no-store',
      }), 'Could not load the saved audio. Upload the original file to try again.');
      if (!blob.size) throw new Error('The saved audio is empty. Upload the original file to try again.');
      const filename = `${baseName(job.filename || job.name || 'transcription') || 'transcription'}.mp3`;
      const audioFile = new File([blob], filename, { type: blob.type || 'audio/mpeg' });
      const replacement = await startTranscription({
        audioFile,
        transcriptionName: job.name || baseName(job.filename) || 'Transcription',
        // Jobs made with the removed local model retry with the current one.
        model: job.model && job.model !== 'whisper.cpp-base' ? job.model : settings.model,
        language: job.language || '',
        prompt: settings.prompt || '',
      });
      try {
        await apiData(api.DELETE('/api/v1/transcriptions/{id}', { params: { path: { id: job.id } } }), 'The retry started, but the previous failed transcription could not be deleted.');
        setJobs((current) => current.filter((item) => item.id !== job.id));
      } catch (cause) {
        setGlobalError(`Retry started${replacement.name ? ` as “${replacement.name}”` : ''}, but the previous failed transcription could not be deleted: ${cause.message}`);
      }
    } catch (cause) {
      if (cause.keyValidation) {
        setView('settings');
        setError('');
        setGlobalError('');
      } else {
        setGlobalError(cause.message || 'Could not retry this transcription.');
      }
    } finally {
      setRetryingJobId(null);
      setUploadProgress(null);
    }
  };

  const deleteTranscription = async (job) => {
    if (!job || ['processing', 'queued'].includes(job.status) || deletingJobId || retryingJobId) return;
    setDeletingJobId(job.id);
    setGlobalError('');
    try {
      await apiData(api.DELETE('/api/v1/transcriptions/{id}', { params: { path: { id: job.id } } }), 'Could not delete this transcription.');
      setJobs((current) => current.filter((item) => item.id !== job.id));
      if (selectedJobId === job.id) {
        const nextJob = orderedJobs.find((item) => item.id !== job.id);
        if (nextJob) await selectJob(nextJob.id);
        else openNewTranscription();
      }
    } catch (cause) {
      setGlobalError(cause.message || 'Could not delete this transcription.');
    } finally {
      setDeletingJobId(null);
    }
  };

  const removeFile = () => {
    setFile(null);
    setFileName('');
    if (fileInput.current) fileInput.current.value = '';
  };

  const costInfo = useMemo(() => {
    if (!file) return null;
    if (settings.provider === 'assemblyai') {
      const rate = ASSEMBLYAI_MODEL_COST_PER_HOUR[settings.model];
      if (rate == null) return { title: 'Pricing details', amount: '—', detail: `No published rate for ${modelLabel(settings.model)}.` };
      const unitRate = `$${rate.toFixed(2)} per audio hour`;
      if (!Number.isFinite(audioDuration) || audioDuration <= 0) {
        return {
          title: 'Estimated cost',
          amount: '—',
          detail: `${modelLabel(settings.model)} · ${unitRate} · ${durationUnavailable ? 'Duration unavailable in this browser.' : 'Reading media duration…'} Estimate assumes one audio channel; multichannel files are billed per channel.`,
          pricingURL: ASSEMBLYAI_PRICING_URL,
        };
      }
      const estimate = audioDuration / 3600 * rate;
      return {
        title: 'Estimated cost',
        amount: `$${estimate.toFixed(estimate < 0.01 ? 4 : 2)} USD`,
        detail: `${modelLabel(settings.model)} · About ${formatDuration(audioDuration)} · ${unitRate} · Estimate assumes one audio channel; multichannel files are billed per channel.`,
        pricingURL: ASSEMBLYAI_PRICING_URL,
      };
    }
    if (!Number.isFinite(audioDuration) || audioDuration <= 0) {
      return { title: 'Estimated cost', amount: '—', detail: durationUnavailable ? 'Duration unavailable in this browser; estimate can’t be calculated.' : 'Reading media duration…' };
    }
    const rate = MODEL_COST_PER_MINUTE[settings.model];
    if (rate == null) return { title: 'Pricing details', amount: 'Token-based', detail: `Billed by input and output tokens · ${formatDuration(audioDuration)}` };
    const estimate = audioDuration / 60 * rate;
    return { title: 'Estimated cost', amount: `$${estimate.toFixed(estimate < 0.01 ? 4 : 2)} USD`, detail: `About ${formatDuration(audioDuration)} · $${rate.toFixed(3)} per audio minute` };
  }, [file, audioDuration, durationUnavailable, settings.model, settings.provider]);
  const selectedJobError = selectedJob ? jobErrorCopy(selectedJob) : { title: '', detail: '' };

  const copyTranscript = async () => {
    try {
      await navigator.clipboard.writeText(selectedJob?.transcript || '');
      setCopyLabel('Copied');
      setTimeout(() => setCopyLabel('Copy text'), 1500);
    } catch {
      setGlobalError('Could not copy the transcript.');
    }
  };

  const downloadTranscript = () => {
    const blob = new Blob([selectedJob?.transcript || ''], { type: 'text/plain;charset=utf-8' });
    const link = document.createElement('a');
    link.href = URL.createObjectURL(blob);
    link.download = `${baseName(selectedJob?.name || selectedJob?.filename || 'transcript') || 'transcript'}.txt`;
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
  };

  const canDelete = selectedJob && !['processing', 'queued'].includes(selectedJob.status) && !deletingJobId && !retryingJobId;
  const hasTranscript = selectedJob?.status === 'complete' && Boolean(selectedJob.transcript);
  const jobName = (job) => job.name || job.filename || 'Transcription';

  if (selectedJobId) lastJobId.current = selectedJobId;

  const goBack = () => {
    const previous = orderedJobs.find((job) => job.id === lastJobId.current) || orderedJobs[0];
    if (previous && (view !== 'job' || !selectedJob)) selectJob(previous.id);
  };

  const stepJob = (step) => {
    if (!orderedJobs.length) return;
    const index = orderedJobs.findIndex((job) => job.id === selectedJobId);
    const next = orderedJobs[index < 0 ? 0 : Math.max(0, Math.min(orderedJobs.length - 1, index + step))];
    selectJob(next.id);
    document.getElementById(`job-${next.id}`)?.scrollIntoView({ block: 'nearest' });
  };

  const onKeyDown = (event: KeyboardEvent) => {
    if (pendingDelete) return;
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
      event.preventDefault();
      setPaletteOpen((open) => !open);
      return;
    }
    const target = event.target as HTMLElement;
    if (paletteOpen || event.metaKey || event.ctrlKey || event.altKey || target.closest('input, textarea, [contenteditable="true"]')) return;
    const key = event.key.toLowerCase();
    // Don't leave a focus ring behind on the row the keyboard just moved away from.
    if (['c', 'j', 'k', 'escape'].includes(key)) (document.activeElement as HTMLElement | null)?.blur();
    if (key === '/') { event.preventDefault(); setPaletteOpen(true); }
    else if (key === 'c') { event.preventDefault(); openNewTranscription(); }
    else if (key === 'j') stepJob(1);
    else if (key === 'k') stepJob(-1);
    else if (key === 'escape') goBack();
    else if (key === ' ' && !target.closest('button, a, label') && audioRef.current) { event.preventDefault(); toggleAudio(audioRef.current); }
  };
  const keyHandler = useRef(onKeyDown);
  keyHandler.current = onKeyDown;
  useEffect(() => {
    const listener = (event: KeyboardEvent) => keyHandler.current(event);
    window.addEventListener('keydown', listener);
    return () => window.removeEventListener('keydown', listener);
  }, []);

  const commands: Command[] = [
    { id: 'new', group: 'Actions', label: 'New transcription', icon: <Icon name="plus" />, hint: 'C', run: openNewTranscription },
    ...(view === 'job' && hasTranscript ? [
      { id: 'copy', group: 'Actions', label: 'Copy transcript', icon: <Icon name="copy" />, run: copyTranscript },
      { id: 'download', group: 'Actions', label: 'Download transcript', icon: <Icon name="download" />, run: downloadTranscript },
    ] : []),
    ...(view === 'job' && canDelete ? [{ id: 'delete', group: 'Actions', label: 'Delete transcription…', icon: <Icon name="trash" />, run: () => setPendingDelete(selectedJob) }] : []),
    { id: 'settings', group: 'Actions', label: 'Open settings', icon: <Icon name="settings" />, run: openSettings },
    ...orderedJobs.map((job) => ({ id: `job-${job.id}`, group: 'Transcriptions', label: jobName(job), icon: <StatusIcon status={job.status} progress={job.progress} />, run: () => selectJob(job.id) })),
  ];

  const providerName = settings.provider === 'assemblyai' ? 'AssemblyAI' : 'OpenAI';

  return (
    <div className={`shell${isMacDesktop ? ' mac-desktop' : ''}`}>
      <aside className="sidebar" aria-label="Transcription navigation">
        <Brand />
        <div className="section-tabs" role="tablist" aria-label="Sections">
          <button type="button" role="tab" aria-selected={section === 'transcriptions'} onClick={() => setSection('transcriptions')}>Transcription</button>
          <button type="button" role="tab" aria-selected={section === 'studying'} onClick={() => setSection('studying')}>Studying</button>
        </div>
        {section === 'transcriptions' ? <>
        <div className="sidebar-actions">
          <button type="button" className="nav-item" onClick={openNewTranscription} aria-current={view === 'new' ? 'page' : undefined}><Icon name="plus" /><span>New transcription</span><kbd>C</kbd></button>
          <button type="button" className="nav-item" onClick={() => setPaletteOpen(true)}><Icon name="search" /><span>Search</span><kbd>{MOD}K</kbd></button>
        </div>
        <nav className="jobs-list" aria-label="Transcriptions">
          {orderedJobs.length ? orderedJobs.map((job, index) => {
            const group = dayGroup(job.created);
            return (
              <React.Fragment key={job.id}>
                {(index === 0 || dayGroup(orderedJobs[index - 1].created) !== group) && <div className="group-label">{group}</div>}
                <button id={`job-${job.id}`} type="button" className="nav-item job-row" aria-current={view === 'job' && job.id === selectedJobId ? 'page' : undefined} onClick={() => selectJob(job.id)} title={jobName(job)}>
                  <StatusIcon status={job.status} progress={job.progress} />
                  <span>{jobName(job)}</span>
                  {['processing', 'queued'].includes(job.status) && <small>{job.progress || 0}%</small>}
                </button>
              </React.Fragment>
            );
          }) : <p className="empty-note">No transcriptions yet.</p>}
        </nav>
        </> : <>
        <div className="sidebar-actions">
          <button type="button" className="nav-item" onClick={() => { setActiveChatId(null); setView('new'); }} aria-current={activeChatId === null ? 'page' : undefined}><Icon name="plus" /><span>New chat</span></button>
        </div>
        <nav className="jobs-list" aria-label="Chats">
          {chats.length ? chats.map((chat, index) => (
            <React.Fragment key={chat.id}>
              {(index === 0 || dayGroup(chats[index - 1].updated) !== dayGroup(chat.updated)) && <div className="group-label">{dayGroup(chat.updated)}</div>}
              <button type="button" className="nav-item job-row" aria-current={chat.id === activeChatId ? 'page' : undefined} onClick={() => { setActiveChatId(chat.id); setView('new'); }} title={chat.title}><Icon name="chat" /><span>{chat.title}</span></button>
            </React.Fragment>
          )) : <p className="empty-note">No chats yet.</p>}
        </nav>
        </>}
        <div className="sidebar-bottom">
          <button type="button" className="nav-item" onClick={openSettings} aria-current={view === 'settings' ? 'page' : undefined}><Icon name="settings" /><span>Settings</span></button>
          <p className="privacy-note">Key stored locally · audio is sent to {providerName}.</p>
        </div>
      </aside>

      <main className="main">
        <header className="topbar">
          <div className="crumbs">
            {section === 'transcriptions' && view === 'job' && selectedJob ? <><span>Transcriptions</span><i>›</i><strong>{jobName(selectedJob)}</strong></> : <strong>{view === 'settings' ? 'Settings' : section === 'studying' ? 'Studying' : view === 'new' ? 'New transcription' : 'Transcriptions'}</strong>}
          </div>
          {section === 'studying' && view !== 'settings' && <div className="topbar-actions">
            {chatgpt?.connected
              ? <button type="button" className="ghost" onClick={signOutChatGPT} disabled={chatgptBusy} title="Sign out of ChatGPT"><span>{chatgpt.email || 'ChatGPT'}{chatgpt.plan ? ` · ${chatgpt.plan}` : ''} · Sign out</span></button>
              : <button type="button" className="button" onClick={signInChatGPT} disabled={chatgptBusy || chatgptWaiting || !chatgpt}>{chatgptWaiting ? 'Waiting for browser…' : 'Sign in with ChatGPT'}</button>}
          </div>}
          {section === 'transcriptions' && view === 'job' && selectedJob && <div className="topbar-actions">
            {hasTranscript && <>
              <button type="button" className="ghost" onClick={copyTranscript}><Icon name={copyLabel === 'Copied' ? 'check' : 'copy'} /><span aria-live="polite">{copyLabel === 'Copied' ? 'Copied' : 'Copy'}</span></button>
              <button type="button" className="ghost" onClick={downloadTranscript} title="Download .txt"><Icon name="download" /><span>Export</span></button>
            </>}
            <button type="button" className="ghost icon-only" onClick={() => setPendingDelete(selectedJob)} disabled={!canDelete} title={['processing', 'queued'].includes(selectedJob.status) ? 'Available when processing finishes' : 'Delete transcription'} aria-label="Delete transcription"><Icon name="trash" /></button>
          </div>}
        </header>

        <div className="content">
          {globalError && <div className="notice error" role="alert">{globalError}</div>}
          {section === 'studying' && view !== 'settings' ? (
            <>
              {chatgptError && <div className="notice error" role="alert">{chatgptError}</div>}
              <ChatView chatId={activeChatId} jobs={jobs} authKey={chatgpt?.connected} onChange={upsertChat} onDeleted={removeChat} />
            </>
          ) : view === 'new' ? (
            <form className="page narrow" key="new" onSubmit={submitTranscription}>
              <h1>New transcription</h1>
              <p className="lede">Drop in an audio or video file.</p>
              {!activeAPIKey.trim() && settingsReady && <div className="notice row" role="note"><span>Connect {providerName} to start.</span><button type="button" className="button" onClick={openSettings}>Set up</button></div>}
              <label className={`dropzone${dragging ? ' drag' : ''}${file ? ' hidden' : ''}`} htmlFor="file-input" onDragEnter={(event) => { event.preventDefault(); setDragging(true); }} onDragOver={(event) => { event.preventDefault(); setDragging(true); }} onDragLeave={(event) => { event.preventDefault(); setDragging(false); }} onDrop={(event) => { event.preventDefault(); setDragging(false); chooseFile(event.dataTransfer.files[0]); }}>
                <input ref={fileInput} id="file-input" type="file" accept="video/*,audio/*,.mp4,.mov,.mkv,.webm,.mp3,.wav,.m4a,.aac,.flac,.ogg" onChange={(event) => chooseFile(event.target.files?.[0])} />
                <Icon name="upload" />
                <span className="drop-title">Drop a file here, or <b>browse</b></span>
                <span className="drop-caption">MP3, WAV, MP4, MOV and more · up to 20 GB</span>
              </label>
              {file && <>
                <div className="selected-file"><Icon name="file" /><span className="file-name">{file.name}</span><small>{prettySize(file.size)}</small><button type="button" className="ghost icon-only" aria-label="Remove file" onClick={removeFile} disabled={uploading}><Icon name="close" /></button></div>
                <TextInput label="Name" maxLength={200} value={fileName} onChange={(event) => setFileName(event.currentTarget.value)} placeholder="Name this transcription" />
              </>}
              <div className="controls">
                <Select label="Model" allowDeselect={false} value={settings.model} onChange={(value) => updateSetting('model', value || DEFAULT_MODEL)} data={availableModels.map(([value, label]) => ({ value, label }))} disabled={uploading} />
                <Select label="Language" allowDeselect={false} value={settings.language || 'auto'} onChange={(value) => updateSetting('language', value && value !== 'auto' ? value : '')} data={LANGUAGES.map(([value, label]) => ({ value, label }))} disabled={uploading} />
              </div>
              <p className="hint">{settings.provider === 'assemblyai' ? assemblyModelDescription(settings.model) : 'Speaker labels separate voices.'}</p>
              <button type="button" className="ghost context-toggle" onClick={() => setAdvancedOpen((open) => !open)} aria-expanded={advancedOpen}>{advancedOpen ? 'Hide context' : 'Add context'}</button>
              {advancedOpen && <Textarea label="Context and vocabulary" rows={3} value={settings.prompt} onChange={(event) => updateSetting('prompt', event.currentTarget.value)} disabled={uploading || isDiarize || settings.provider === 'assemblyai'} placeholder={settings.provider === 'assemblyai' ? 'Unavailable with AssemblyAI.' : isDiarize ? 'Unavailable with speaker diarization.' : 'Names, acronyms, or specialist terms'} />}
              {error && <div className="notice error" role="alert">{error}</div>}
              {uploadProgress !== null && <div className="bar" role="progressbar" aria-label={uploadProgress >= 100 ? 'Audio uploaded; waiting for server response' : 'Audio upload progress'} aria-valuemin={0} aria-valuemax={100} aria-valuenow={uploadProgress}><span style={{ width: `${uploadProgress}%` }} /></div>}
              <div className="form-footer">
                <div className="cost">{costInfo && <><strong>{costInfo.amount}</strong><small>{costInfo.title} · {costInfo.detail}{costInfo.pricingURL && <> · <a href={costInfo.pricingURL} target="_blank" rel="noreferrer">Pricing</a></>}</small></>}</div>
                <button type="submit" className="button primary" disabled={!readyToSubmit}>{validatingKey ? 'Checking API key…' : uploadProgress !== null ? uploadProgress >= 100 ? 'Finishing upload…' : `Uploading… ${uploadProgress}%` : uploading ? 'Preparing…' : 'Start transcription'}</button>
              </div>
            </form>
          ) : view === 'settings' ? (
            <section className="page narrow" key="settings">
              <h1>Settings</h1>
              <p className="lede">Choose a provider and add your API key.</p>
              <div className="section-head"><h2>Provider</h2><span className={`config-status${configStatus.startsWith('Settings could') ? ' failed' : ''}`} aria-live="polite">{configStatus}</span></div>
              <Select aria-label="Transcription provider" allowDeselect={false} value={settings.provider} onChange={(value) => updateSetting('provider', value || 'openai')} data={[{ value: 'openai', label: 'OpenAI' }, { value: 'assemblyai', label: 'AssemblyAI' }]} disabled={!settingsReady || uploading || validatingKey} />
              <p className="hint">Your key stays in this app’s local database and is used when you start a transcription.</p>
              <>
                <div className="section-head"><h2>API key</h2><a href={settings.provider === 'assemblyai' ? 'https://www.assemblyai.com/dashboard/signup' : 'https://platform.openai.com/api-keys'} target="_blank" rel="noreferrer">Get an API key</a></div>
                <PasswordInput aria-label={`${providerName} API key`} value={activeAPIKey} onChange={(event) => updateSetting(settings.provider === 'assemblyai' ? 'assemblyai_api_key' : 'api_key', event.currentTarget.value)} disabled={!settingsReady || uploading || validatingKey} placeholder={settings.provider === 'assemblyai' ? 'Paste your key' : 'sk-…'} autoComplete="off" spellCheck={false} visible={showKey} onVisibilityChange={setShowKey} visibilityToggleButtonProps={{ 'aria-label': 'Toggle API key visibility' }} />
                <div className="key-row"><p className={`hint key-check ${keyCheck.status}`} role="status" aria-live="polite">{keyCheck.message || 'Validate the key before starting a transcription.'}</p><button type="button" className="button" onClick={checkAPIKey} disabled={!settingsReady || !activeAPIKey.trim() || validatingKey || uploading}>{validatingKey ? 'Checking…' : 'Validate key'}</button></div>
              </>
              {error && <div className="notice error" role="alert">{error}</div>}
              <div className="section-head"><h2>Keyboard</h2></div>
              <dl className="shortcuts">
                {[['Command menu', `${MOD}K`], ['New transcription', 'C'], ['Next / previous', 'J / K'], ['Play / pause', 'Space'], ['Back', 'Esc']].map(([label, keys]) => <div key={label}><dt>{label}</dt><dd><kbd>{keys}</kbd></dd></div>)}
              </dl>
            </section>
          ) : selectedJob ? (
            <article className="page job" key={selectedJob.id}>
              <h1>{jobName(selectedJob)}</h1>
              <div className="job-body">
                {['error', 'interrupted'].includes(selectedJob.status) && <div className="notice error job-error" role="alert">
                  <div><strong>{selectedJobError.title}</strong>{selectedJobError.detail && <span>{selectedJobError.detail}</span>}</div>
                  {selectedJob.audio_available ? <button type="button" className="button" onClick={() => retryTranscription(selectedJob)} disabled={!settingsReady || Boolean(retryingJobId) || validatingKey || uploading}>{retryingJobId === selectedJob.id ? uploadProgress !== null ? uploadProgress >= 100 ? 'Upload sent' : `Uploading ${uploadProgress}%` : 'Retrying…' : 'Try again'}</button> : <button type="button" className="button" onClick={chooseAnotherFile}>Choose another file</button>}
                </div>}
                {['processing', 'queued'].includes(selectedJob.status) && <div className="processing" aria-live="polite">
                  <div className="processing-line"><span>{selectedJob.message || 'Transcription is running…'}</span><span>{selectedJob.progress || 0}%</span></div>
                  <div className="bar" role="progressbar" aria-label="Transcription progress" aria-valuemin={0} aria-valuemax={100} aria-valuenow={selectedJob.progress || 0}><span style={{ width: `${selectedJob.progress || 0}%` }} /></div>
                  <p className="hint">{selectedJob.total_parts > 1 ? `Part ${selectedJob.current_part || 1} of ${selectedJob.total_parts} · working in the background.` : 'Working in the background. You can start another transcription.'}</p>
                </div>}
                {selectedJob.audio_available ? <Player key={selectedJob.id} src={transcriptionAudioURL(selectedJob.id)} audioRef={audioRef} />
                  : !['error', 'interrupted'].includes(selectedJob.status) && <p className="hint">{['processing', 'queued'].includes(selectedJob.status) ? 'Preparing audio. The player will appear when it is ready.' : 'No audio was saved for this job.'}</p>}
                {hasTranscript && <Transcript text={selectedJob.transcript} onSeek={selectedJob.audio_available ? (seconds) => { const audio = audioRef.current; if (!audio) return; audio.currentTime = seconds; audio.play().catch(() => {}); } : undefined} />}
              </div>
              <dl className="properties" aria-label="Details">
                <div><dt>Status</dt><dd><StatusIcon status={selectedJob.status} progress={selectedJob.progress} />{statusLabel(selectedJob.status)}</dd></div>
                <div><dt>Model</dt><dd>{modelLabel(selectedJob.model)}</dd></div>
                <div><dt>Language</dt><dd>{languageLabel(selectedJob.language)}</dd></div>
                <div><dt>Duration</dt><dd>{selectedJob.duration ? formatDuration(selectedJob.duration) : ['processing', 'queued'].includes(selectedJob.status) ? 'Processing…' : '—'}</dd></div>
                <div><dt>Created</dt><dd>{dateLabel(selectedJob.created)}</dd></div>
                <div><dt>File</dt><dd title={selectedJob.filename}>{selectedJob.filename || 'Audio recording'}</dd></div>
              </dl>
            </article>
          ) : <section className="page narrow"><p className="empty-note">Choose a transcription from the sidebar, or start a new one.</p></section>}
        </div>
      </main>

      <CommandPalette opened={paletteOpen} onClose={() => setPaletteOpen(false)} commands={commands} />
      <Modal opened={Boolean(pendingDelete)} onClose={() => setPendingDelete(null)} withCloseButton={false} centered size={400} title={undefined} aria-label="Delete transcription" transitionProps={{ transition: 'pop', duration: 120 }}>
        <h2 className="dialog-title">Delete “{pendingDelete ? jobName(pendingDelete) : ''}”?</h2>
        <p className="hint">This also removes its transcript and saved audio.</p>
        <div className="dialog-actions">
          <button type="button" className="button" onClick={() => setPendingDelete(null)}>Cancel</button>
          <button type="button" className="button danger" data-autofocus onClick={() => { deleteTranscription(pendingDelete); setPendingDelete(null); }}>Delete</button>
        </div>
      </Modal>
    </div>
  );
}

class AppErrorBoundary extends React.Component<React.PropsWithChildren, { error: Error | null }> {
  constructor(props: React.PropsWithChildren) {
    super(props);
    this.state = { error: null };
  }

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  render() {
    if (this.state.error) {
      return <main className="app-fatal"><strong>The workspace could not load.</strong><span>{this.state.error.message}</span><button type="button" onClick={() => window.location.reload()}>Reload workspace</button></main>;
    }
    return this.props.children;
  }
}

createRoot(document.getElementById('root')!).render(
  <MantineProvider theme={theme} defaultColorScheme="auto">
    <AppErrorBoundary><App /></AppErrorBoundary>
  </MantineProvider>,
);
