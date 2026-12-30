# Changelog

## 0.4.0

- A tab with the logs of the switch, to search in the last 30 days. Set `logs.listen` and point the switch to it.
- Lines that only make noise can be ignored (`logs.ignore`). The page says how many there were today.

## 0.3.0

- Alerts on Discord for the ports you choose: no link, a group with fewer links, a slow link, and errors that grow. One message when it starts and one when it ends.
- Without internet the alerts wait, and tell when it happened.
- No alerts for what is off on purpose, if you say where to ask (`alerts.quiet_url`).
- When a link changes, its speed and whether it is disabled show at once, not up to 30 seconds later.

## 0.2.0

- History on disk: the last hour, day, week, month or year of every port, with averages and peaks. It survives restarts and updates.
- Who is on each port. Names come from the router if you say where to ask (`hosts_url`), and you can give your own from the page.
- A list of all the devices, with search, to find the ones without a name.
- How much each port moved today, this month and last month. Set `timezone` so that the day starts when yours does.

## 0.1.0

First version.

- Front panel of the switch, live: link, negotiated speed, load and link aggregation groups.
- Traffic of every port every 2 seconds, with a graph of the last hour.
- Balance between the members of each aggregation group, and a warning when one is down.
- Errors and discards, in total and in the last hour.
- CPU, memory, temperature and fan of the switch.
- A simulated switch (`-demo`) to try it without hardware.
