import { parentPort, workerData, isMainThread } from 'node:worker_threads';

const { default: path } = await import('node:path');
parentPort.postMessage([workerData * 2, isMainThread, typeof require, path.basename(import.meta.filename)]);
