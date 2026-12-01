# Portfolio Lens

Portfolio Lens is a mobile-first web app for Indian retail investors who want to understand the stocks they currently own. They can ask in their own words what their holdings are worth, which stock accounts for the largest share, and what recent events might be relevant. The goal is to explain what matters to their own holdings in rupees and show the prices, dates, and sources behind the answer.

## What the user sees

The user connects an Angel One account to view their equity holdings or opens **Explore example**, which uses a clearly labeled fictional portfolio and needs no credentials. They can view invested cost, current value, and unrealized gain or loss, then type or speak a follow-up in the same conversation.

The demo follows three questions:

1. **How is my portfolio performing?** Show the current value, unrealized gain or loss, and the largest holding’s share of the portfolio.
2. **How much did ARBOR move today?** Compare the latest trade with the previous reference close and explain the rupee impact at the example’s share count.
3. **Why did it move today?** Carry ARBOR forward from the previous question and show dated, linked evidence as possible context. A price move and a nearby headline alone cannot establish what caused the move.

The product hypothesis is that showing **how many rupees are at stake for the user** makes a stock move or a hypothetical drop easier to understand. The dedicated downside scenario feature is planned.

## Current state and scope

- The fictional demo has been checked on a mobile-sized browser. The Angel One connection is implemented locally. Verification against a real account is pending.
- English typing and local voice work in the prototype. The mic supports editable dictation. Voice mode sends a transcript after a pause, lets Piper read the answer, and reopens the mic for a follow-up in the same chat. Faster-Whisper Base INT8 transcribes both. A real microphone and speaker check on the recording device is pending. Hindi and Hinglish are planned.
- The Go backend calculates financial figures from holdings and quotes. The interface shows which snapshot it used and flags missing data. Current unrealized gain or loss compares the current value with the cost of shares still held. The app’s scope is current equity holdings. Trading, personalized buy or sell advice, mutual funds, and historical portfolio returns are outside this version.

## Hackathon context

- Portfolio Lens is being built for **India Runs on Voice**, the Scaler × Wispr Flow hackathon for voice-first tools built around how people in India speak and work. The app uses voice for follow-up questions about a portfolio and keeps the numbers and sources visible. [Official hackathon page](https://hackos.scaler.com/wispr/)
- The organizers publish submission rules and judging criteria with each round. The detailed Round 2 rubric has yet to be verified for this project. [Organizer FAQ](https://hackos.scaler.com/wispr/#faq) · [Hackathon dashboard](https://hackos.scaler.com/wispr/dashboard.html)
- The jury deck and video are separate submission artifacts. The repository includes a credential-free Docker Compose launch for the fictional example. See the [README](README.md) for startup.
