## Mail, Telegram and the bell

Mail goes through laravel-go's mailer (`MAIL_MAILER`). The cms adds `smtp` (`MAIL_HOST`, `MAIL_PORT`,
`MAIL_USERNAME`, `MAIL_PASSWORD`, `MAIL_SCHEME`), which laravel-go does not have yet.
