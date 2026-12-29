# Backups

Every night at 4 the server copies the database and all new project files to the folder of `-backup`, which belongs on another disk. After copying it opens the copy, checks it and looks for every file it names. The Queue page shows the last good backup and has a button for one now. Fourteen database copies are kept. Files that you delete stay in the backup.

`deploy/backup-pull.yaml` fetches the same to a second machine at 5.

Models are not in it. They can be downloaded again.

## Restore

1. Stop the server.
2. Make an empty data folder. Copy the newest `db/studio-*.db` into it as `studio.db`, and the folder `projects` next to it.
3. Start the server with `-data` and that folder.
