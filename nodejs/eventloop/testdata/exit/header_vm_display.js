// An uncaught error a vm script decorated (displayErrors) is reported with its source line once.
require('vm').runInThisContext('throw new Error("fatal")', { filename: 'fatal.js' });
