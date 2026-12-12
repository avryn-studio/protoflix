/* The editor's sheet of each card (ADR 0038): what it does, when to use it, how. Loaded with the editor only. French is the reference. */
import type { CardDoc } from '../fr/cardDocs'

export type { CardDoc }

export const cardDocs: Record<string, CardDoc> = {
  // Events and answers.
  'event.surface_render': {
    what: 'Starting point: runs when someone opens one of the module’s surfaces (screens).',
    when: 'For each surface declared in the Module tab: this is where you build what it shows.',
    how: [
      'Pick the surface in the “surface” setting.',
      'Link “then” to the cards that prepare the page.',
      'End every path with “Return a page”.',
    ],
    pins: {
      params: 'The parameters given to the surface, all texts.',
      item: 'The work on screen, when the surface sits on a work’s page or in the player.',
      position_ms: 'The playback position, in milliseconds, when the surface is in the player.',
      locale: 'The person’s language, for example “en”.',
      audience: '“admin” for an administrator, “member” for a member.',
    },
    example: 'When “home” is shown, read a feed, make a row of cards, then “Return a page”.',
    tip: 'A surface has one show event only. It has 1.8 seconds: a path that returns nothing is an error.',
  },
  'event.surface_action': {
    what: 'Starting point: runs when someone presses a button or sends a form of the module.',
    when: 'To react to an action you made with “Action of the module” or “Form”.',
    how: [
      'Set “surface” and “action”: the same name as in “Action of the module”.',
      'Read what was sent in “values” with “Read a field”.',
      'End with an answer: “Return a message”, “Refresh the surface”, “Open a page of the module”…',
    ],
    pins: {
      values: 'What the person filled in the form, one value per field key.',
      params: 'The action’s parameters, all texts.',
      item: 'The work on screen, if there is one.',
    },
    example: 'On the “save” action, keep the value received with “Keep a value”, then “Return a message”.',
    tip: 'One card per surface and action pair. It has 1.8 seconds and must end with an answer.',
  },
  'event.settings_changed': {
    what: 'Starting point: runs when the administrator saves the module’s settings.',
    when: 'To prepare something as soon as the settings change, for example clearing kept values that are now wrong.',
    how: [
      'Link “then” to the cards to run.',
      'Read the new settings with “Read a setting”.',
      'No answer is expected at the end.',
    ],
    tip: 'One per module. It has 8 seconds.',
  },
  'event.timer': {
    what: 'Starting point: runs on its own, at a regular interval.',
    when: 'For background work, such as reading a feed every hour and keeping the result for display.',
    how: [
      'Set “every_min”: the minutes between two runs, from 15 to 10,080 (one week).',
      'Link “then” to the work to do.',
      'Keep the result with “Keep a value” or a kept variable.',
    ],
    example: 'Every 60 minutes, an “HTTP request” then “Keep a value” for the home page.',
    tip: 'The first run comes after the first interval, not at start. 4 at most per module, 30 seconds each.',
  },
  'event.check': {
    what: 'Starting point: runs when the server asks whether the module is in working order.',
    when: 'To tell the administrator that a setting is missing or that the service contacted no longer answers.',
    how: [
      'Link “then” to the checks, for example “Read a setting” then “Is empty”.',
      'End every path with “Return the state”.',
      'Without this card, the module is taken to be in good order.',
    ],
    example: 'If the feed’s address is empty, “Return the state” on “setup_needed”; otherwise “ok”.',
    tip: 'One per module, 8 seconds. An error not caught gives the state “error” with its message.',
  },
  'return.screen': {
    what: 'Ends the showing of a screen drawn in the Screens tab, by giving it its values.',
    when: 'When the screen is drawn in the Screens tab: the logic only has to work out what it shows.',
    how: [
      'Choose the screen in the “surface” setting.',
      'Its pins are the values declared in “This screen”: link each to what works it out.',
      'Nothing runs after this card.',
    ],
    example: 'Read an RSS feed, then link its “elements” to the screen’s “articles” value.',
    tip: 'Add or rename a value in the Screens tab: this card’s pins follow.',
  },
  'return.page': {
    what: 'Ends the showing of a surface by sending the page built.',
    when: 'At the end of every path of “When a surface is shown”.',
    how: [
      'Link “blocks” to your blocks, often gathered by “Join blocks”.',
      'Give a “title” if the page needs one.',
      'Nothing runs after this card.',
    ],
    tip: 'Only after “When a surface is shown”. 200 blocks at most; the title is cut at 120 characters.',
  },
  'return.toast': {
    what: 'Ends an action by showing a short message to the person.',
    when: 'To confirm that an action worked, or say why it did not.',
    how: [
      'Write the message in “text”.',
      'Pick a “tone” if needed: neutral, ok, progress, warning or error.',
    ],
    example: '“Return a message” with the text “Saved” and the tone “ok”.',
    tip: 'Only after “When a surface action runs”. The text is cut at 200 characters; an unknown tone is an error.',
  },
  'return.refresh': {
    what: 'Ends an action by asking to show the surface again.',
    when: 'When the action changed what the page shows: the page is built again with the new data.',
    how: [
      'Place it at the end of the path of “When a surface action runs”.',
      'It has no pin to link.',
    ],
    example: 'A “Reload” button: its action clears a kept value, then “Refresh the surface”.',
    tip: 'Only after “When a surface action runs”.',
  },
  'return.open_surface': {
    what: 'Ends an action by opening another page of the module.',
    when: 'When an action must lead elsewhere, for example after a choice, to a detail page.',
    how: [
      'Pick the page in the “surface” setting.',
      'Give it “parameters” if needed, made by “Make a record”.',
    ],
    pins: { params: 'The parameters given to the page opened: 10 at most, lower-case names, text values.' },
    tip: 'Only after “When a surface action runs”. For a button that opens a page directly, use the other “Open a page of the module”, from the interface.',
  },
  'return.open_item': {
    what: 'Ends an action by opening the page of a work of the catalogue.',
    when: 'When the action found a work to show, for example a random pick.',
    how: [
      'Link “item” to the work’s id.',
      'A text becomes a work with “Convert” set to “item”.',
    ],
    tip: 'Only after “When a surface action runs”. An empty work is an error.',
  },
  'return.form': {
    what: 'Ends an action by showing a form to fill in.',
    when: 'When the action must ask for something before going on, for example a confirmation or a name.',
    how: [
      'Build the form with “Form” and its “Form field” cards.',
      'Link its “blocks” to “form”.',
      'Sending the form runs the action set in its button.',
    ],
    tip: 'Only after “When a surface action runs”. Blocks without a form give an error.',
  },
  'return.check': {
    what: 'Ends the check by giving the module’s state.',
    when: 'At the end of every path of “When the module is checked”.',
    how: [
      'Set “state”: ok (all is well), setup_needed (to configure) or error (broken).',
      'Explain in “message” what to do, above all if it is not “ok”.',
    ],
    example: 'Empty access key: “setup_needed” with “Fill in the key in the settings.”',
    tip: 'Only after “When the module is checked”. The message is cut at 500 characters.',
  },

  // Flow.
  'flow.sequence': {
    what: 'Runs several chains of cards one after the other, in order.',
    when: 'To keep a graph readable when several independent steps follow each other.',
    how: [
      'Set “count”: the number of outputs, from 2 to 16.',
      'Link each numbered output to a chain of cards.',
      'Output 1 finishes entirely before output 2.',
    ],
    tip: 'If a chain ends with an answer (“Return…”), the run stops there and the next ones do not happen.',
  },
  'flow.if': {
    what: 'Picks the path to follow according to a true or false condition.',
    when: 'As soon as what follows depends on a situation: an empty value, a number too large, a failed request.',
    how: [
      'Link “condition” to a yes-or-no value, for example “Is empty” or “Compare numbers”.',
      'Link “if true” to the path when it is true, “else” to the path when it is false.',
    ],
    example: '“HTTP request”, then “If” on its “ok” output: read the answer, else a notice.',
    tip: 'To pick only a value, without changing path, “Pick a value” is simpler.',
  },
  'flow.switch': {
    what: 'Picks one path among several according to a text.',
    when: 'When a text can take several known values, each with its own chain.',
    how: [
      'Write the cases in “cases”, one text per line (64 at most).',
      'Link “value” to the text to compare.',
      'Each case has its output; “default” is used when none matches.',
    ],
    example: 'According to the “view” parameter: “list” to a list, “grid” to a row of cards.',
    tip: 'The comparison is exact: capitals and spaces count. “Transform a text” helps clean it first.',
  },
  'flow.for_each': {
    what: 'Repeats a chain of cards for each element of a list.',
    when: 'To handle every article of a feed, every line of an answer, every kept key.',
    how: [
      'Link “list” to the list to go through.',
      'Link “each” to the cards to repeat; they read “element” and “index”.',
      'Link “done” to what follows, run once the list is finished.',
      'To gather results, append them to a variable with “Append to a list” and “Set a variable”.',
    ],
    pins: {
      item: 'The element of the current turn.',
      index: 'Its place in the list, starting at 0.',
    },
    example: 'For each article of the feed: make a “Card”, append it to the “cards” variable.',
    tip: '10,000 elements at most. Each card of each turn counts in the budget of 10,000 cards per run.',
  },
  'flow.try': {
    what: 'Tries a chain of cards and, if one fails, runs another path instead of stopping everything.',
    when: 'Around what may go wrong without it being serious: a request, reading JSON, a conversion.',
    how: [
      'Link the try output (shown as “each”) to the cards that may fail.',
      'Link “on error” to what to do then; “error” gives the message.',
      'Link “then” to what follows, run in both cases.',
    ],
    pins: { error: 'The error’s message, to show or to write to the log.' },
    example: 'Try reading the feed; on error, “Write to the log” then a “Notice”.',
    tip: 'A budget exceeded (too many cards, too much time, memory or requests) is not caught: the run stops.',
  },
  'flow.fail': {
    what: 'Stops the run with an error message you write.',
    when: 'When going on makes no sense, for example an unexpected answer from a service.',
    how: [
      'Write the reason in “message”.',
      'Inside “Try”, the error is caught and “on error” runs.',
      'Otherwise the run fails; in the check, the state becomes “error” with this message.',
    ],
    tip: 'Nothing the run meant to keep is written when it fails.',
  },

  // Data: yes or no, conversion.
  'bool.logic': {
    what: 'Combines two yes-or-no conditions into one.',
    when: 'When you need two conditions at once, or at least one of the two.',
    how: [
      'Set “op”: and (both true), or (at least one true), xor (only one of the two).',
      'Link “a” and “b” to the two conditions.',
    ],
    example: 'Setting filled “and” request succeeded, then “If”.',
    tip: 'With and, “b” is not computed if “a” is false; with or, not if “a” is true.',
  },
  'bool.not': {
    what: 'Turns a condition around: true becomes false, false becomes true.',
    when: 'When you have the opposite of the condition you need, for example “is not empty”.',
    how: ['Link “a” to a yes-or-no value.', '“result” gives the opposite.'],
  },
  'convert.to': {
    what: 'Changes a value from one type to another: text, number, yes or no, work, date, JSON or record.',
    when: 'When two pins do not have the same type, for example a JSON field to use as a work, or a number read as text.',
    how: [
      'Set “to” to the type wanted.',
      'Link “value” to the value to convert.',
      'To yes or no, a text “true”, “1”, “yes”, “oui” gives true; “false”, “0”, “no”, “non” or empty gives false.',
    ],
    example: 'An id read in JSON, converted to “item”, then “Open a work”.',
    tip: 'An impossible conversion is an error, which “Try” can catch. For a number written by a person, “Read a number” is more lenient.',
  },

  // Data: dates.
  'date.add': {
    what: 'Moves a date forward or back by an amount of time.',
    when: 'To work out a due date, a deadline or “a week ago”.',
    how: [
      'Set “unit”: seconds, minutes, hours or days.',
      'Link “date” and “amount”; a negative amount moves back.',
    ],
    example: '“Now” minus 7 days, to keep only recent articles.',
  },
  'date.diff': {
    what: 'Works out the time between two dates.',
    when: 'To know how long ago something happened, or how long is left.',
    how: [
      'Set “unit”: seconds, minutes, hours or days.',
      'Link “from” to the first date and “to” to the second.',
      '“amount” is “to” minus “from”: it may be negative or have decimals.',
    ],
    tip: 'Round the result with “Round” before showing it.',
  },
  'date.format': {
    what: 'Writes a date as a text.',
    when: 'To show a date, or send it to a service that expects a given format.',
    how: [
      'Set “format”: date (2026-11-08), datetime (2026-11-08 14:30), time (14:30), rfc3339…',
      'unix_s, unix_ms and unix_ns write the seconds, milliseconds or nanoseconds since 1970.',
    ],
    tip: 'The time is always in universal time (UTC), not the person’s time.',
  },
  'date.now': {
    what: 'Gives the current date and time.',
    when: 'To date what you keep, or compare a date with now.',
    how: ['No input: just link “date” where needed.'],
    tip: 'It is the time the run started: it does not change during the run.',
  },
  'date.parse': {
    what: 'Reads a date written in a text.',
    when: 'When a date comes as text, from a JSON answer or a setting, and you need to compute with it.',
    how: [
      'Link “text” to the written date.',
      'Formats read: RFC 3339 (2026-11-08T14:30:00Z), RFC 1123 (that of RSS feeds) or YYYY-MM-DD.',
      '“ok” is false if the text is not a date.',
    ],
    tip: 'A date without a time zone is read in universal time.',
  },

  // Data: JSON.
  'json.get': {
    what: 'Fetches a value inside a JSON document, following a path.',
    when: 'After “Read JSON”, to take the part of the answer you need.',
    how: [
      'Write the path in “path”: names separated by dots, such as “data.items”.',
      'A number in the path takes an element of an array: “items.0” is the first.',
      '“ok” is false if the path does not exist or leads to null.',
    ],
    example: 'Path “data.title”, then “Convert” to text to show it.',
    tip: 'The result is still JSON: convert it with “Convert” to use it as a text or a number.',
  },
  'json.items': {
    what: 'Turns a JSON array into a list, to go through it element by element.',
    when: 'When an answer holds a list of results to show or filter.',
    how: [
      'Link “JSON” to an array, often taken with “Read a JSON path”.',
      'Send “list” to “For each element”.',
    ],
    tip: 'If the JSON is not an array, the list is empty, without an error. 10,000 elements at most.',
  },
  'json.parse': {
    what: 'Reads a text written in JSON so that its values can be taken out.',
    when: 'Just after an “HTTP request” to a service that answers in JSON.',
    how: [
      'Link “text” to the answer’s “body”.',
      'Then use “Read a JSON path” or “Elements of a JSON array”.',
    ],
    tip: 'A text that is not JSON is an error: put the reading inside “Try” if the answer may be an error page.',
  },
  'json.stringify': {
    what: 'Writes a value as JSON text.',
    when: 'To send data in a request’s body, or write it to the log to look at it.',
    how: [
      'Link “value” to a record, a list or any other value.',
      '“text” gives the matching JSON.',
    ],
    example: '“Make a record” with “name” and “rating”, then “Write as JSON”, then the body of a POST request.',
    tip: 'A secret is never written as JSON: for a body with a secret, use “Secret template”.',
  },

  // Data: lists.
  'list.append': {
    what: 'Adds an element at the end of a list and gives the new list.',
    when: 'To gather results one by one, usually in a “For each element” loop.',
    how: [
      'Link “list” to the starting list and “element” to what to add.',
      'Keep the result with “Set a variable”: the original list is not changed.',
    ],
    example: 'Read the “cards” variable, append the turn’s card, then “Set a variable” “cards”.',
  },
  'list.concat': {
    what: 'Puts two lists end to end to make one.',
    when: 'To gather results from two sources, for example two feeds.',
    how: ['Link “a” then “b”: the elements of “a” come first.'],
    tip: 'The list made has 10,000 elements at most.',
  },
  'list.contains': {
    what: 'Says whether a list holds a value.',
    when: 'To check that something is already known, for example an id already seen.',
    how: [
      'Link “list” and “value”.',
      'Numbers are compared as numbers, the rest as exact text.',
    ],
    example: 'Does the list of kept keys hold the article’s id? If not, keep it.',
  },
  'list.count': {
    what: 'Counts the elements of a list.',
    when: 'To show a total, or know whether a list is empty or too long.',
    how: ['Link “list”; “count” gives the count.'],
  },
  'list.filter': {
    what: 'Keeps only the elements of a list that meet a condition.',
    when: 'To remove from a list what you do not need: articles without an image, values too small…',
    how: [
      'Set “op”: eq (equal), ne (different), contains, lt (smaller), gt (larger)…',
      'For a list of records, write in “field” the name of the field to look at.',
      'Link “value” to what to compare with (not needed for empty and not_empty).',
    ],
    example: 'Articles of a feed, “field” = “summary”, op “not_empty”: only those with a summary.',
    tip: 'lt and gt compare numbers or dates with each other; otherwise they compare texts in alphabetical order.',
  },
  'list.get': {
    what: 'Takes an element of a list by its place.',
    when: 'For the first result, the last, or a given element.',
    how: [
      'Link “list” and “index”: 0 is the first.',
      'A negative index counts from the end: −1 is the last.',
      '“ok” is false if the place does not exist; the element is then empty.',
    ],
  },
  'list.make': {
    what: 'Makes a list from values linked one by one.',
    when: 'To make a small fixed list, such as the buttons of a bar or the choices of a field.',
    how: [
      'Set “count”: the number of input pins, from 0 to 32.',
      'Link each numbered pin to an element; an empty pin is skipped.',
    ],
    example: 'Two “Button” cards in a list, then “Buttons”.',
  },
  'list.reverse': {
    what: 'Turns a list around: the last element becomes the first.',
    when: 'To show the most recent first, when the list comes from oldest to newest.',
    how: ['Link “list”; the output is the list reversed.'],
  },
  'list.slice': {
    what: 'Takes a part of a list.',
    when: 'To limit or cut a long list: show only the first results, keep the last ones, or page through it.',
    how: [
      'Link “start”: the place of the first element kept, 0 for the first.',
      'Link “count” to keep that many; left empty, the part goes to the end.',
      'A negative start counts from the end: −5 takes the last 5.',
    ],
    example: 'Start 0, count 10: the first ten articles.',
  },
  'list.sort': {
    what: 'Puts a list in increasing or decreasing order.',
    when: 'To sort articles by date, results by rating or names alphabetically.',
    how: [
      'Set “order”: asc (increasing) or desc (decreasing).',
      'For a list of records, write in “field” the field to sort by.',
      'Numbers and dates are sorted as such, the rest alphabetically.',
    ],
    example: 'Articles of a feed, “field” = “published”, “desc”: the most recent first.',
    tip: 'Two equal elements keep their order. Sorting a long list counts a little more in the card budget.',
  },

  // Data: numbers.
  'number.compare': {
    what: 'Compares two numbers and says whether the comparison is true.',
    when: 'Before an “If”, to know whether a value goes past a limit or reaches a threshold.',
    how: [
      'Set “op”: eq (equal), ne (different), lt (a < b), le (a ≤ b), gt (a > b) or ge (a ≥ b).',
      'Link “a” and “b”.',
    ],
    example: 'The request’s “status”, “ge” 400: the request failed.',
  },
  'number.format': {
    what: 'Writes a number as a text, in the chosen style.',
    when: 'To show a number in a page: a count, a percentage, a duration.',
    how: [
      'Set “style”: plain (as is), integer (rounded), fixed1 or fixed2 (1 or 2 digits after the point).',
      'percent multiplies by 100: 0.25 gives “25%”.',
      'duration reads milliseconds: 95,000 gives “1:35”.',
    ],
    tip: 'The decimal separator is always the point.',
  },
  'number.math': {
    what: 'Does a calculation between two numbers.',
    when: 'To add, subtract, multiply, divide, or keep the smaller or the larger.',
    how: [
      'Set “op”: add, sub, mul, div, mod (remainder of the division), min or max.',
      'Link “a” and “b”; “result” gives a op b.',
    ],
    example: 'Position in milliseconds “div” 1000: the position in seconds.',
    tip: 'Dividing by zero is an error, as is a result that is not a number.',
  },
  'number.parse': {
    what: 'Reads a number written in a text.',
    when: 'When a number comes as text, for example a parameter or a form field.',
    how: [
      'Link “text”; spaces around are ignored and a comma counts as a point.',
      '“ok” is false if the text is not a number; the number is then 0.',
    ],
    tip: 'Unlike “Convert”, a text that is not a number is not an error.',
  },
  'number.round': {
    what: 'Rounds a number, or removes its sign.',
    when: 'To get a whole number before showing it or using it as an index.',
    how: [
      'Set “op”: round (to the nearest), floor (down), ceil (up), abs (without sign).',
      'Link “a”.',
    ],
  },

  // Data: records.
  'record.get': {
    what: 'Reads a field of a record, by its name.',
    when: 'To take one piece of information from a record: an article’s title, a form value, a parameter.',
    how: [
      'Write the field’s name in “field” and pick its type in “type”.',
      'Link “record” to the record to read.',
      '“ok” is false if the field does not exist; the value is then empty.',
    ],
    example: 'Article of a feed, field “title” of type text, then “Card”.',
    tip: 'A field present but of another type is an error: pick the right type, or read it as text then “Convert”.',
  },
  'record.make': {
    what: 'Makes a record: a set of values, each under a name.',
    when: 'To prepare parameters, gather several values to keep together, or build a JSON body.',
    how: [
      'Write the fields’ names in “fields”, one per line (32 at most).',
      'Each name becomes an input pin: link the value to it.',
      'A pin left empty adds no field.',
    ],
    example: 'Fields “id” and “page” for the parameters of “Open a page of the module”.',
  },
  'record.set': {
    what: 'Adds or replaces a field in a record, and gives the new record.',
    when: 'To complete an existing record without redoing it all.',
    how: [
      'Write the field’s name in “field”.',
      'Link “record” and “value”.',
      'The original record is not changed: use the output.',
    ],
  },

  // Data: texts.
  'text.contains': {
    what: 'Says whether a text holds a part of text.',
    when: 'To spot a word in a title, an answer or a message.',
    how: ['Link “text” and “part”.', '“result” is true if the part is found.'],
    tip: 'Capitals count. Pass both through “Transform a text” on lower to ignore them.',
  },
  'text.equals': {
    what: 'Says whether two texts are exactly the same.',
    when: 'To compare a parameter, an answer or a setting with an expected value.',
    how: ['Link “a” and “b”.', '“result” is true if they are identical.'],
    tip: 'Capitals and spaces count. For several possible values, “Switch” is handier.',
  },
  'text.format': {
    what: 'Writes a text with {holes}, filled by the values linked.',
    when: 'To compose a sentence, a title or an address with values that change.',
    how: [
      'Write the template in “template”, for example “{count} articles”.',
      'Each {name} becomes an input pin: link a value of any type to it.',
      'The template can be written in each language; the person sees theirs.',
    ],
    example: '“Updated on {date}” with a date written by “Write a date”.',
    tip: 'Hole names are lower case, without accents. Every language must have the same holes.',
  },
  'text.join': {
    what: 'Puts a list of texts together into a single text.',
    when: 'To make a sentence from a list: names separated by commas, lines.',
    how: [
      'Link “list” to the list of texts.',
      'Put in “separator” what goes between two elements, for example “, ”.',
      'Without a separator, the texts are stuck together.',
    ],
  },
  'text.length': {
    what: 'Counts the characters of a text.',
    when: 'To check that a text is not too long, or that it is not empty.',
    how: ['Link “text”; “length” gives the number of characters.'],
  },
  'text.regex': {
    what: 'Searches or replaces in a text according to a pattern (a regular expression).',
    when: 'When a simple search is not enough: take out a number, check a shape, clean a text.',
    how: [
      'Write the pattern in “pattern”.',
      'Set “op”: match (does the text match?), find (the first find), find_all (all of them), replace.',
      'With find and find_all, if the pattern has brackets, the content of the first ones is given.',
      'With replace, “replacement” can reuse a group with $1.',
    ],
    example: 'Pattern “(\\d+) min”, op find: the number of minutes in “Length: 42 min”.',
    tip: 'The text read is 1 MiB at most. The syntax is RE2: no backtracking, time stays reasonable.',
  },
  'text.repeat': {
    what: 'Repeats a text several times.',
    when: 'To make a small pattern, such as stars for a rating.',
    how: ['Link “text” and “count”: how many times, from 0 to 1000.'],
    example: '“★” repeated 4 times for a rating of 4.',
    tip: 'More than 1000 times, or a negative count, is an error.',
  },
  'text.replace': {
    what: 'Replaces a part of a text with another, everywhere in it.',
    when: 'To fix or clean a text: remove a word, change a separator.',
    how: [
      'Link “text”, then “old” (what to look for).',
      'Link “new”; left empty, the old part is just removed.',
    ],
    tip: 'If “old” is empty, the text stays as it is. For a more flexible pattern, “Regular expression”.',
  },
  'text.slice': {
    what: 'Takes a part of a text, by the place of its characters.',
    when: 'To shorten a text, or take its first or last characters.',
    how: [
      'Link “start”: 0 for the first character; negative, it counts from the end.',
      'Link “count” to take that many characters; empty, to the end.',
    ],
    example: 'Start 0, count 140: a summary cut at 140 characters.',
  },
  'text.split': {
    what: 'Cuts a text into a list, at each separator.',
    when: 'To read a list written in a single text: keywords separated by commas, lines.',
    how: [
      'Link “text” and “separator”, for example “,”.',
      '“list” gives the pieces, without the separator.',
    ],
    example: 'A setting “action,comedy” cut at “,” gives two genres.',
    tip: 'Spaces around the pieces stay: clean them with “Transform a text” on trim.',
  },
  'text.transform': {
    what: 'Puts a text in lower or upper case, or removes the spaces at its start and end.',
    when: 'Before comparing texts written by people, or to clean a value received.',
    how: ['Set “op”: trim (remove spaces around), lower (lower case) or upper (upper case).'],
  },
  'text.unique_id': {
    what: 'Makes a new random identifier of 16 characters.',
    when: 'To give a unique name to something you keep, such as a note or a list entry.',
    how: ['No input: link “id” where needed.'],
    example: 'Key “note:” followed by a new identifier, then “Keep a value”.',
    tip: 'Each card that reads its output gets a different id: to reuse it, first keep it in a variable.',
  },

  // Data: values.
  'value.is_empty': {
    what: 'Says whether a value is empty.',
    when: 'To check that a setting is filled, that a list has elements or that an answer holds something.',
    how: [
      'Link “value” to any value.',
      'Empty means: an empty text, an empty list or record, zero, false, or nothing.',
    ],
    example: '“Read a setting” of the address, “Is empty”, then “If”: ask to configure the module.',
    tip: 'Beware: the number 0 and the value false count as empty.',
  },
  'value.select': {
    what: 'Gives one value or another according to a condition.',
    when: 'To pick a text, a tone or an image according to a situation, without making two paths.',
    how: [
      'Link “condition” to a yes-or-no value.',
      'Link “if true” and “if false” to the two possible values, of the same type.',
    ],
    example: 'Request succeeded: tone “ok”, otherwise tone “error”.',
    tip: 'Only the value picked is computed.',
  },

  // Network.
  'http.request': {
    what: 'Contacts a service on the Internet or the local network and reads its answer.',
    when: 'To fetch data from a site or an API, or send something to it.',
    how: [
      'Set “method”: GET to read, POST, PUT, PATCH or DELETE to send.',
      'Write a full “url” in https://, or pick a text setting in “setting” and a path in “path”.',
      'The {holes} of the address, after the host, become pins; so do the names in “headers”.',
      'Read “status”, “ok” and “body”; “body” often goes through “Read JSON”.',
    ],
    pins: {
      status: 'The answer’s code, for example 200 or 404.',
      ok: 'True if the code is between 200 and 299.',
      body: 'The answer’s body, as text. When sending, what to send.',
      headers: 'The answer’s headers, with lower-case names.',
    },
    example: 'GET https://example.org/api/{id}, then “Read JSON” on the body.',
    tip: '20 requests per run, an answer of 4 MiB at most. A secret goes only in a header or the body, never in the address.',
  },
  'rss.parse': {
    what: 'Reads an RSS or Atom feed and gives the list of its articles.',
    when: 'After an “HTTP request” to the address of a news, podcast or blog feed.',
    how: [
      'Link “text” to the request’s “body”.',
      '“title” gives the feed’s name, “items” the list of articles.',
      'Each article is a record: title, link, summary, published (a date), id.',
    ],
    example: 'Request, “Read an RSS or Atom feed”, “For each element”, then “Read a field” “title”.',
    tip: '500 articles at most. An article without a date has no “published” field. A text that is not a feed is an error.',
  },
  'xml.parse': {
    what: 'Reads an XML document and turns it into JSON so that its values can be taken out.',
    when: 'When a service answers in XML and it is not an RSS or Atom feed.',
    how: [
      'Link “text” to the answer’s body.',
      'Each element becomes an object; its attributes are called “@name”, its text “#text”.',
      'An element holding only text becomes that text; repeated elements become an array.',
      'Then read with “Read a JSON path”, starting with the root element’s name.',
    ],
    tip: '50,000 elements and 64 levels of nesting at most. A text that is not XML is an error.',
  },

  // Storage.
  'store.delete': {
    what: 'Erases a kept value, by its key.',
    when: 'To forget something kept: a preference reset, an element removed from a list.',
    how: [
      'Set “scope”: subject (the person watching) or module (for everyone).',
      'Link “key” to the value’s key.',
    ],
    tip: 'The erasing is done only at the end, if the run succeeds. subject is possible only from a surface.',
  },
  'store.get': {
    what: 'Reads a value kept under a key.',
    when: 'To find what another run kept: a preference, a cache, a counter.',
    how: [
      'Set “scope”: subject (for the person watching, under a pseudonym) or module (for everyone).',
      'Pick the value’s “type”, the one it was kept with.',
      'Link “key”; “ok” is false if nothing is kept under this key.',
    ],
    example: 'Read “last_feed” (module), otherwise make the request.',
    tip: 'A value kept with another type gives an error. subject is possible only from a surface.',
  },
  'store.keys': {
    what: 'Gives the list of kept keys, optionally those starting with a prefix.',
    when: 'To go through everything you kept of one kind, for example all the notes.',
    how: [
      'Set “scope”: subject or module.',
      'Link “prefix” to keep only the keys starting that way; empty, all of them.',
      'The keys are in alphabetical order.',
    ],
    example: 'Prefix “note:”, then “For each element” and “Read a kept value”.',
  },
  'store.set': {
    what: 'Keeps a value under a key, to find it again in a later run.',
    when: 'To remember a person’s preference, a request’s result or a counter.',
    how: [
      'Set “scope”: subject (for the person watching) or module (for everyone).',
      'Link “key”, a name of your choice, and “value”.',
      'Read it back with “Read a kept value”, picking the same type.',
    ],
    example: 'In “Every so often”, keep the articles read under “articles” (module).',
    tip: 'Written at the end, only if the run succeeds. 1000 keys at most; never a secret. subject needs a surface.',
  },
  'var.get': {
    what: 'Reads the value of a variable.',
    when: 'To take back a value you set aside, for example a list built in a loop.',
    how: [
      'First create the variable in the list of variables, with its type, its lifetime and its starting value.',
      'Pick it in the “name” setting.',
      'The value read is always the latest, even in a loop.',
    ],
    tip: 'A variable of lifetime subject can be read only from a surface.',
  },
  'var.set': {
    what: 'Changes the value of a variable.',
    when: 'To set a value aside and take it back further on, or from one run to the next.',
    how: [
      'Pick the variable in the “name” setting.',
      'Link “value” to the new value; the “value” output gives it again.',
      'Lifetime run: forgotten at the end. subject or module: kept, for the person or for everyone.',
    ],
    example: 'In a loop: “Get a variable” “cards”, “Append to a list”, then “Set a variable” “cards”.',
    tip: 'A kept variable is written only if the run succeeds. A secret goes only in a variable of lifetime run.',
  },

  // Settings.
  'secret.format': {
    what: 'Like “Text template”, but the text made stays a secret.',
    when: 'To compose an authorisation header or a request body that holds a secret key.',
    how: [
      'Write the template in “template”, for example “Bearer {key}”.',
      'Each {name} becomes a pin: link a secret to it, for example “Read a setting”.',
      'Link “secret” to a header or the body of an “HTTP request”.',
    ],
    tip: 'The result can go only into a request: never into a page, the log or what is kept.',
  },
  'settings.get': {
    what: 'Reads a setting of the module, filled in by the administrator.',
    when: 'To use an address, an access key, a number or an option the administrator picks.',
    how: [
      'First create the setting in the Module tab.',
      'Pick it in “key”.',
      'The type of “value” follows the setting: text, number, yes or no, or secret.',
    ],
    example: '“Read a setting” “feed_url”, “Is empty”, then “If” in the check.',
    tip: 'A setting not filled in gives an empty value. A secret setting can go only into a request’s header or body.',
  },

  // Interface: actions.
  'ui.action_invoke': {
    what: 'Prepares an action of the module, to give to a button, a card, a row or a form.',
    when: 'So that a press runs your own logic: save, reload, delete…',
    how: [
      'Write the action’s name in “action”.',
      'Add the card “When a surface action runs” with the same surface and this name.',
      'Tick “destructive” for an action that erases, and give a “confirm” text if it must be asked.',
    ],
    pins: {
      params: 'Values passed to the action: 10 at most, lower-case names, texts.',
      confirm: 'The question asked before running the action.',
    },
    example: 'Action “reload” for a “Button” “Reload”.',
  },
  'ui.action_open_item': {
    what: 'Prepares opening the page of a work, to give to a button, a card or a row.',
    when: 'So that pressing a card leads to the matching work of the catalogue.',
    how: ['Link “item” to the work’s id.', 'Link “action” to the “action” input of a “Card”, “Row” or “Button”.'],
    tip: 'An empty work is an error.',
  },
  'ui.action_open_surface': {
    what: 'Prepares opening another page of the module, to give to a button, a card or a row.',
    when: 'To move between the module’s pages, for example from a row to a full page.',
    how: [
      'Pick the page in “surface”.',
      'Give it “parameters” if it needs them.',
      'Link “action” to the “action” input of a “Card”, “Row” or “Button”.',
    ],
    pins: { params: 'Values passed to the page: 10 at most, lower-case names, texts.' },
  },
  'ui.action_play': {
    what: 'Prepares playing a work, to give to a button, a card or a row.',
    when: 'So that a press starts playback directly instead of opening the work’s page.',
    how: ['Link “item” to the work’s id.', 'Link “action” to a “Card”, “Row” or “Button”.'],
    tip: 'An empty work is an error.',
  },

  // Interface: blocks.
  'ui.actions': {
    what: 'Shows a bar of buttons.',
    when: 'To offer actions on a page: reload, open, settings.',
    how: ['Make each button with “Button”.', 'Gather them with “Make a list”, then link to “buttons”.'],
    tip: '12 buttons at most: the next ones are ignored.',
  },
  'ui.button': {
    what: 'Makes a button, with its text and what it does.',
    when: 'For each button of a “Buttons” bar.',
    how: [
      'Write its “label”.',
      'Link “action” to an action card: “Action of the module”, “Open a page of the module”…',
      'Pick an icon (“icon”) and a style (“style”) if needed: primary, secondary or selected.',
    ],
    tip: 'The label is cut at 60 characters.',
  },
  'ui.card': {
    what: 'Makes a card: a tile with a title, an image and an action.',
    when: 'For each element of a “Row of cards”, such as a film poster or an article.',
    how: [
      'Write the “title”, the only required field.',
      'Add “subtitle”, “badge”, “image” and “action” if needed.',
      'Gather the cards in a list, then “Row of cards”.',
    ],
    pins: {
      badge: 'A small highlighted text, for example “New” (40 characters).',
      progress: 'A progress bar, from 0 to 1.',
      tone: 'The colour: neutral, ok, progress, warning or error.',
      id: 'An id of the card; without one, it is numbered.',
    },
    tip: 'The image comes from “Image of the module” or “Image of a work”. An unknown tone is an error.',
  },
  'ui.cards': {
    what: 'Shows a row of cards.',
    when: 'To show a visual collection: works, articles, channels.',
    how: [
      'Pick the shape in “shape”: poster, wide or square.',
      'Link “cards” to a list of “Card”.',
    ],
    tip: '200 cards at most: the next ones are ignored.',
  },
  'ui.choice': {
    what: 'Makes a choice for a form field with a list.',
    when: 'For each option of a “Form field” of type choice.',
    how: [
      'Write the “value”, received by the action, and the “label”, seen by the person.',
      'Gather the choices in a list, then link it to the field’s “choices”.',
    ],
    example: 'Value “fr”, label “French”.',
    tip: '50 choices at most per field.',
  },
  'ui.empty': {
    what: 'Shows an empty state: a title and a text when there is nothing to show.',
    when: 'When a list is empty, to say why rather than show a blank page.',
    how: ['Write the “title”, and an explaining “text” if needed.'],
    example: '“No articles” with “The feed holds nothing for now.”',
  },
  'ui.field': {
    what: 'Makes a form field: a box to fill in, tick or choose from.',
    when: 'For each piece of information asked in a “Form”.',
    how: [
      'Write the key in “key”: the name under which the value arrives in “values”.',
      'Pick “type”: bool (tick box), int (number), text or choice (list).',
      'Write the “label”, and the “help” and starting “value” if needed.',
      'Set “required”, “min”, “max” or “max_length” to frame the input.',
    ],
    pins: { choices: 'For the choice type: the list of “Choice of a field”.' },
    tip: 'The key is lower case, without spaces or accents.',
  },
  'ui.form': {
    what: 'Shows a form with its fields and its send button.',
    when: 'To ask the person for information: a name, a preference, a confirmation.',
    how: [
      'Give it a name in “id”.',
      'Link “fields” to a list of “Form field” (from 1 to 20).',
      'Write the button’s text and link its action to an “Action of the module”.',
      'The action receives the answers in “values” of “When a surface action runs”.',
    ],
    tip: 'The button’s action must be “Action of the module”: a form cannot open a page or a work.',
  },
  'ui.image_asset': {
    what: 'Gives an image shipped with the module, to place in a card or a row.',
    when: 'For a logo, an illustration or an icon of the module’s own.',
    how: ['First add the image to the module.', 'Pick it in “name”.', 'Link “image” to a “Card” or a “Row”.'],
  },
  'ui.image_item': {
    what: 'Gives the image of a work of the catalogue, to place in a card or a row.',
    when: 'To show a work’s poster in a card or a row.',
    how: ['Link “item” to the work’s id.', 'Link “image” to a “Card” or a “Row”.'],
    tip: 'An empty work is an error.',
  },
  'ui.join': {
    what: 'Gathers several blocks into one set, in order.',
    when: 'When a page has several parts: a notice, then a list, then buttons.',
    how: [
      'Set “count”: the number of inputs, from 2 to 16.',
      'Link each numbered input to blocks; an empty input is skipped.',
      'Link the output to “Return a page” or to a “Section”.',
    ],
  },
  'ui.list': {
    what: 'Shows a list of rows.',
    when: 'To show elements one under the other, with a detail or a value on the right.',
    how: ['Make each row with “Row”.', 'Gather them in a list, then link it to “rows”.'],
    tip: '200 rows at most: the next ones are ignored.',
  },
  'ui.notice': {
    what: 'Shows a notice: a text that stands out.',
    when: 'To point out a problem, a state or an important piece of information at the top of a page.',
    how: ['Write the “text”.', 'Pick a “tone” if needed: neutral, ok, progress, warning or error.'],
    example: 'In “on error”: “The feed cannot be reached for now”, tone “warning”.',
    tip: 'The text is cut at 600 characters. An unknown tone is an error.',
  },
  'ui.row': {
    what: 'Makes a row of a list: a title, a detail, a value and an action.',
    when: 'For each element of a “List”.',
    how: [
      'Write the “title”, the only required field.',
      'Add “detail”, “value”, “image” and “action” if needed.',
      'Gather the rows in a list, then “List”.',
    ],
    pins: {
      detail: 'A secondary text, under the title (200 characters).',
      value: 'A short text on the right, such as a date or a count (40 characters).',
      progress: 'A progress bar, from 0 to 1.',
      tone: 'The colour: neutral, ok, progress, warning or error.',
    },
  },
  'ui.section': {
    what: 'Groups blocks under a title.',
    when: 'To split a page into named parts.',
    how: ['Write the “title” and a “subtitle” if needed.', 'Link “blocks” to the section’s content.'],
    tip: 'The title is cut at 120 characters, the subtitle at 200.',
  },
  'ui.stat': {
    what: 'Makes a figure to show: a label and a value.',
    when: 'For each figure of a “Figures” block.',
    how: [
      'Write the “label” (what it is) and the “value” (the figure, as text).',
      'Pick a “tone” if needed.',
    ],
    example: 'Label “Articles”, value “12”, made by “Write a number”.',
    tip: 'The value is a text of 40 characters at most: write the number with “Write a number”.',
  },
  'ui.stats': {
    what: 'Shows a few figures side by side.',
    when: 'For a summary at a glance: a total, a number of elements, a state.',
    how: ['Make each figure with “Figure”.', 'Gather them in a list, then link it to “stats”.'],
    tip: '12 figures at most: the next ones are ignored.',
  },
  'ui.text': {
    what: 'Shows a paragraph of text.',
    when: 'For an explanation, a description or any running text.',
    how: ['Link “text” to the content.'],
    tip: 'The text is cut at 600 characters.',
  },

  // Log.
  'log.write': {
    what: 'Writes a line in the server’s log, read by the administrator.',
    when: 'To keep a trace of a problem, for example a request that failed.',
    how: [
      'Set “level”: debug, info, warn or error.',
      'Link “message” to the text to write, often made by “Text template”.',
    ],
    example: 'On error: “Feed unreadable: {error}”, level warn.',
    tip: '20 lines per second at most. The person watching sees nothing: for them, use a message or a notice.',
  },

  // Functions.
  'function.call': {
    what: 'Runs one of your functions, then goes on.',
    when: 'To reuse the same chain of cards in several places without copying it.',
    how: [
      'Pick the function in “function”.',
      'Its inputs and outputs appear as the card’s pins.',
      'Link “then” to what follows, run when the function has finished.',
    ],
    example: 'A “fetch_feed” function that reads the feed, called by the showing and by the check.',
    tip: 'A function cannot call itself; 8 levels of calls at most.',
  },
  'function.entry': {
    what: 'The start of a function: where the values given by the call arrive.',
    when: 'Each function has exactly one: the function starts there.',
    how: [
      'Define the function’s inputs: they become this card’s outputs.',
      'Link “then” to the function’s cards.',
    ],
  },
  'function.return': {
    what: 'Ends a function and sends its results back to the card that called it.',
    when: 'At the end of every path of a function that has outputs.',
    how: [
      'Define the function’s outputs: they become this card’s inputs.',
      'Link the results to them.',
    ],
    tip: 'A function that has outputs and ends without this card causes an error.',
  },
}
